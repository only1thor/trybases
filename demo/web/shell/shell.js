// SPDX-License-Identifier: MIT
// The demo shell: boots unkernel with the bases payload, starts bases in the
// guest, and answers the Service Worker's relayed requests with vm.fetch().
import "/shell/compat.js";
import { createKernel } from "/sdk/web.mjs";
import { CookieJar } from "/shell/cookies.js";
import { startGuide } from "/shell/guide.js";
import { authPopup, isAuthPath, signInPath } from "/shell/auth.js";
import { installSplitFetch } from "/shell/splitdisk.js";

// The payload disk is published as chunk files; the SDK reads it as one image.
installSplitFetch("/img/payload.ext4", "/img/payload.json");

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

/** The persistent data disk's store name (IndexedDB, this origin only). */
const DISK_NAME = "basesdemo";
/** Set by the Reset button; consumed by the next boot, before the disk is opened. */
const RESET_KEY = "bases-demo-reset";
/** One tab runs the server (the data disk must have one writer); others show it. */
const LOCK = "bases-demo-server";

async function start() {
	if (!("serviceWorker" in navigator)) throw new Error("This browser has no Service Workers.");
	if (typeof WebAssembly.Suspending !== "function") throw new Error("This browser has no JSPI (WebAssembly.Suspending).");
	// The worker takes requests only once it controls this origin.
	navigator.serviceWorker.addEventListener("message", onRelay);
	const reg = await navigator.serviceWorker.register("/sw.js", { scope: "/" });
	await navigator.serviceWorker.ready;
	log(`service worker ${reg.active ? "active" : "installing"}`);
	mark("sw");
	// No COOP/COEP from the host: the worker adds them; reload once to get them.
	if (!crossOriginIsolated && !sessionStorage.getItem("bases-demo-coi-reload")) {
		sessionStorage.setItem("bases-demo-coi-reload", "1");
		log("reloading for cross-origin isolation");
		location.reload();
		return new Promise(() => {});
	}
	sessionStorage.removeItem("bases-demo-coi-reload");
	if (!navigator.locks) return boot();
	await navigator.locks.request(LOCK, { ifAvailable: true }, async (lock) => {
		if (!lock) return follow();
		await boot();
		await new Promise(() => {}); // hold the lock while this tab lives
	});
}

/** Another tab runs the server: show it through the relay instead. */
function follow() {
	demo.state = "follower";
	log("the server is running in another tab of this browser");
	status("Your server is running in another tab. Keep that tab open.");
	$("reset").hidden = true;
	$("open").hidden = false;
	document.body.classList.add("ready");
	$("app").src = "/";
}

/** Delete the saved server if the Reset button asked for it. */
async function resetIfAsked() {
	if (localStorage.getItem(RESET_KEY) !== "1") return;
	localStorage.removeItem(RESET_KEY);
	localStorage.removeItem("bases-demo-guide-hidden");
	jar.cookies = [];
	jar.save();
	const names = new Set([`kwdisk:${DISK_NAME}-v1`]);
	for (const d of (await indexedDB.databases?.()) ?? []) if (d.name?.includes(DISK_NAME)) names.add(d.name);
	for (const name of names) {
		await new Promise((ok, fail) => {
			const r = indexedDB.deleteDatabase(name);
			r.onsuccess = r.onblocked = () => ok();
			r.onerror = () => fail(r.error);
		});
	}
	log(`server reset: deleted ${[...names].join(", ")}`);
}

async function boot() {
	await resetIfAsked();
	status("Booting Linux…");
	const origin = location.origin;
	vm = await createKernel({
		distro: `${origin}/img/alpine.erofs`,
		disks: [
			{ kind: "http", url: `${origin}/img/payload.ext4`, readOnly: true }, // /dev/wdb
			{ kind: "data", template: "bundled", name: DISK_NAME }, // /data, kept in IndexedDB
		],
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
	startGuide({ exec: demo.exec, frame: $("app") });
	watchSignIn();
}

/** With the guide hidden: offer sign-in (in a popup) when the frame lands on bases' login page. */
function watchSignIn() {
	const frame = $("app"), btn = $("signin");
	const update = () => {
		let path = "";
		try { path = frame.contentWindow.location.pathname; } catch { /* not loaded */ }
		btn.hidden = !isAuthPath(path) || !$("guide").hidden;
	};
	frame.addEventListener("load", update);
	$("guide-close").addEventListener("click", update);
	btn.addEventListener("click", () => authPopup(frame, () => signInPath(frame)).catch((err) => status(err.message)));
}

/** Relay one request from the Service Worker to the guest router. */
async function onRelay(event) {
	const d = event.data, port = event.ports[0];
	if (d?.t === "sw-error") { console.warn(`[sw] relay failed: ${d.message}`); return; }
	if (!port || d?.t !== "bases-fetch" || !vm) return; // not ours, or not booted: another shell may answer
	// This page load went through the worker: forget an earlier skip (fallback.html).
	if (d.mode === "navigate") sessionStorage.removeItem(`bases-demo-bypass:${d.path}`);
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

$("reset").addEventListener("click", () => {
	if (!confirm("Reset your server? This deletes its users, passkey registrations and installed services in this browser.")) return;
	localStorage.setItem(RESET_KEY, "1");
	location.reload();
});

start().catch((err) => {
	demo.state = "failed";
	demo.error = String(err?.stack ?? err);
	status(`Could not start: ${err.message ?? err}`);
	log(demo.error);
});
