// SPDX-License-Identifier: MIT
// The demo shell: boots unkernel with the bases payload, starts bases in the
// guest, and answers the Service Worker's relayed requests with vm.fetch().
import "/shell/compat.js";
import { createKernel } from "/sdk/web.mjs";
import { CookieJar } from "/shell/cookies.js";

const ROUTER_PORT = 8080;
const $ = (id) => document.getElementById(id);
const t0 = performance.now();
const log = (msg) => {
	const line = `[${((performance.now() - t0) / 1000).toFixed(2)}s] ${msg}`;
	$("log").textContent += line + "\n";
	console.log(line);
};
const status = (s) => { $("status").textContent = s; };

/** Exposed for tests and the console. */
const demo = (window.basesDemo = { state: "booting", log: [], timings: {} });
const mark = (k) => { demo.timings[k] = Math.round(performance.now() - t0); };

const jar = new CookieJar(localStorage, "bases-demo-cookies");
let vm = null;

async function boot() {
	if (!("serviceWorker" in navigator)) throw new Error("This browser has no Service Workers.");
	if (typeof WebAssembly.Suspending !== "function") throw new Error("This browser has no JSPI (WebAssembly.Suspending).");
	// The worker takes requests only once it controls this origin.
	navigator.serviceWorker.addEventListener("message", onRelay);
	const reg = await navigator.serviceWorker.register("/sw.js", { scope: "/" });
	await navigator.serviceWorker.ready;
	log(`service worker ${reg.active ? "active" : "installing"}`);
	mark("sw");

	status("Booting Linux…");
	const origin = location.origin;
	vm = await createKernel({
		distro: `${origin}/img/alpine.erofs`,
		disks: [{ kind: "http", url: `${origin}/img/payload.ext4`, readOnly: true }],
		log: (m) => log(`kernel: ${m}`),
	});
	vm.onOutput?.(() => {});
	mark("kernel");
	log("kernel up");

	status("Starting bases…");
	const env = { BASES_PUBLIC_URL: origin, BASES_DOMAIN: location.hostname };
	const r = await vm.exec("sh", ["-c", "mkdir -p /opt/bases && (mountpoint -q /opt/bases || mount -o ro /dev/wdb /opt/bases) && sh /opt/bases/boot.sh"],
		{ user: "root", env, timeout: 120000 });
	for (const l of (r.stdout + r.stderr).split("\n").filter(Boolean)) log(l);
	if (r.exitCode !== 0) throw new Error(`boot.sh exited ${r.exitCode}`);
	mark("bases");
	demo.exec = async (script) => vm.exec("sh", ["-c", script], { user: "root", timeout: 300000 });
	demo.logs = async (n = 40) => (await demo.exec(`tail -n ${n} /var/log/bases.log`)).stdout;
	demo.state = "ready";
	status("Your server is running.");
	$("open").hidden = false;
	document.body.classList.add("ready");
	$("app").src = "/";
}

/** Relay one request from the Service Worker to the guest router. */
async function onRelay(event) {
	const d = event.data, port = event.ports[0];
	if (!port || d?.t !== "bases-fetch" || !vm) return; // not ours, or not booted: another shell may answer
	port.postMessage({ t: "accept" });
	let cancelled = false;
	port.onmessage = (e) => { if (e.data?.t === "cancel") cancelled = true; };
	try {
		const url = new URL(d.path, location.origin);
		const headers = new Headers();
		for (const [k, v] of d.headers) {
			const n = k.toLowerCase();
			if (n === "host" || n === "cookie" || n === "connection" || n.startsWith("x-bases-")) continue;
			headers.append(k, v);
		}
		headers.set("X-Bases-Relay", "1");
		headers.set("X-Forwarded-Proto", location.protocol.replace(":", ""));
		headers.set("X-Forwarded-Host", location.host);
		const cookie = jar.header(url.pathname);
		if (cookie) headers.set("X-Bases-Cookie", cookie);
		if (d.method !== "GET" && d.method !== "HEAD") {
			const ct = d.headers.find(([k]) => k.toLowerCase() === "content-type")?.[1] ?? "";
			const kind = d.body == null ? "none" : Object.prototype.toString.call(d.body);
			console.log(`[relay] ${d.method} ${url.pathname} body=${d.body?.byteLength ?? 0} bytes (${kind}) type=${ct}`);
		}
		const res = await vm.fetch(`http://localhost:${ROUTER_PORT}${d.path}`, {
			method: d.method, headers, body: d.body ?? undefined,
		});
		const sc = res.headers.get("x-bases-set-cookie");
		if (sc) jar.store(JSON.parse(atob(sc)), url.pathname);
		if (res.status >= 400) console.warn(`[relay] ${d.method} ${url.pathname} -> ${res.status}`);
		port.postMessage({ t: "head", status: res.status, statusText: res.statusText, headers: [...res.headers] });
		if (res.body) {
			const reader = res.body.getReader();
			for (;;) {
				if (cancelled) { await reader.cancel(); break; }
				const { done, value } = await reader.read();
				if (done) break;
				const buf = value.buffer.slice(value.byteOffset, value.byteOffset + value.byteLength);
				port.postMessage({ t: "chunk", data: buf }, [buf]);
			}
		}
		port.postMessage({ t: "end" });
	} catch (err) {
		port.postMessage({ t: "error", message: String(err?.message ?? err), status: 502 });
	}
}

boot().catch((err) => {
	demo.state = "failed";
	demo.error = String(err?.stack ?? err);
	status(`Could not start: ${err.message ?? err}`);
	log(demo.error);
});
