// SPDX-License-Identifier: MIT
// Service Worker for the bases-in-a-tab demo (scope /). Adapted from
// unkernel's web/public/vm-sw.js (MIT, Pooya Parsa).
//
// Every same-origin request outside the shell's own files is relayed to the
// open shell page that runs the VM; the page sends it to the guest's path
// router with vm.fetch() and streams the response back. So bases' own UI is
// at / and services at /s/<name>/, in this tab, an iframe or a second tab.
//
// Cookies: browsers neither apply Set-Cookie from responses built here nor
// show this worker the Cookie header, so the page keeps the cookie jar and
// the guest router speaks X-Bases-Cookie / X-Bases-Set-Cookie (relay mode).
//
// Protocol over a MessagePort per request (page that owns the VM answers):
//   page -> sw: {t:"accept"}, {t:"head", status, statusText, headers},
//               {t:"chunk", data}..., {t:"end"} | {t:"error", message, status}
//   sw -> page: {t:"cancel"}
"use strict";

const SHELL = /^\/(shell\/|sdk\/|img\/|sw\.js$|THIRD-PARTY\.md$)/;
const ACCEPT_MS = 5000;
const HEAD_MS = 120000;
const COEP = "require-corp";
const DROP = new Set(["connection", "keep-alive", "transfer-encoding", "upgrade", "proxy-connection",
	"set-cookie", "set-cookie2", "x-bases-set-cookie",
	"cross-origin-embedder-policy", "cross-origin-resource-policy", "cross-origin-opener-policy"]);
const NULL_BODY = new Set([101, 103, 204, 205, 304]);

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("fetch", (event) => {
	const url = new URL(event.request.url);
	if (url.origin !== location.origin) return;
	if (SHELL.test(url.pathname)) {
		// Shell pages: add COOP/COEP in case the host did not (the shell
		// reloads once to pick them up). Everything else goes straight through.
		if (event.request.mode === "navigate") event.respondWith(isolate(event.request));
		return;
	}
	// Extend the worker's lifetime now, synchronously: Firefox rejects a
	// waitUntil() made after the handler returned ("Failed to load ''").
	let finish;
	event.waitUntil(new Promise((r) => { finish = r; }));
	const path = url.pathname + url.search;
	event.respondWith(relay(event, path, finish).catch((err) => {
		// Never reject respondWith (the browser then shows only "Failed to
		// load"): answer 502 and tell the shell what failed.
		finish();
		report(`${event.request.method} ${path} (${event.request.mode}): ${err?.name ?? "Error"}: ${err?.message ?? err}`);
		return text(502, `The relay failed: ${err?.message ?? err}`);
	}));
});

/** A shell page with cross-origin isolation headers set. */
async function isolate(req) {
	const res = await fetch(req);
	if (res.type === "opaqueredirect" || res.status === 0 || res.headers.get("cross-origin-embedder-policy")) return res;
	const headers = new Headers(res.headers);
	headers.set("cross-origin-opener-policy", "same-origin");
	headers.set("cross-origin-embedder-policy", COEP);
	return new Response(res.body, { status: res.status, statusText: res.statusText, headers });
}

/** Show a relay failure in the shell tabs' consoles. */
async function report(msg) {
	console.error("[sw]", msg);
	for (const c of await self.clients.matchAll({ type: "window", includeUncontrolled: true })) {
		if (new URL(c.url).pathname.startsWith("/shell/")) c.postMessage({ t: "sw-error", message: msg });
	}
}

function text(status, msg) {
	return new Response(`${msg}\n`, {
		status,
		headers: { "content-type": "text/html; charset=utf-8", "cache-control": "no-store",
			"cross-origin-embedder-policy": COEP, "cross-origin-resource-policy": "same-origin" },
	});
}

function asleep() {
	return text(503, `<!doctype html><meta charset=utf-8><title>Your server is asleep</title>
<body style="font:16px system-ui;max-width:32em;margin:4em auto">
<h1>Your server is asleep</h1>
<p>This page is served by the bases server running in another tab of this browser,
and that tab is closed. <a href="/shell/" target="_blank">Wake it up</a>, then reload this page.</p>`);
}

async function relay(event, path, finish) {
	const req = event.request;
	const body = req.method === "GET" || req.method === "HEAD" ? null : await req.arrayBuffer();
	const all = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
	const shells = all.filter((c) => new URL(c.url).pathname.startsWith("/shell/"));
	if (!shells.length) { finish(); return asleep(); }

	return new Promise((resolve) => {
		let owner = null, timer = 0, ctrl = null;
		const ports = [];
		const settle = (res) => { clearTimeout(timer); resolve(res); };
		const end = () => { clearTimeout(timer); for (const p of ports) p.close(); finish(); };
		const msg = { t: "bases-fetch", method: req.method, path, headers: [...req.headers], body,
			mode: req.mode, dest: req.destination };
		for (const c of shells) {
			const ch = new MessageChannel();
			ports.push(ch.port1);
			ch.port1.onmessage = (e) => onMessage(ch.port1, e.data);
			c.postMessage(msg, [ch.port2]);
		}
		timer = setTimeout(() => { settle(asleep()); end(); }, ACCEPT_MS);

		function onMessage(p, d) {
			if (!d || typeof d.t !== "string") return;
			if (!owner) {
				if (d.t !== "accept") return;
				owner = p;
				for (const q of ports) if (q !== p) q.close();
				clearTimeout(timer);
				timer = setTimeout(() => { p.postMessage({ t: "cancel" }); settle(text(504, "The server did not answer in time.")); end(); }, HEAD_MS);
				return;
			}
			if (p !== owner) return;
			if (d.t === "head") head(d);
			else if (d.t === "chunk" && ctrl) ctrl.enqueue(new Uint8Array(d.data));
			else if (d.t === "end") { ctrl?.close(); ctrl = null; end(); }
			else if (d.t === "error") {
				if (ctrl) { ctrl.error(new Error(d.message)); ctrl = null; }
				else settle(text(d.status || 502, d.message || "The relay failed."));
				end();
			}
		}

		function head(d) {
			const headers = new Headers();
			for (const [k, v] of d.headers) {
				if (DROP.has(k.toLowerCase())) continue;
				try { headers.append(k, v); } catch { /* refused by the browser */ }
			}
			// Same COOP as the shell, so the shell keeps its handle on the sign-in popup.
			headers.set("cross-origin-opener-policy", "same-origin");
			headers.set("cross-origin-embedder-policy", COEP);
			headers.set("cross-origin-resource-policy", "same-origin");
			let stream = null;
			if (!NULL_BODY.has(d.status) && req.method !== "HEAD") {
				stream = new ReadableStream({
					start(c) { ctrl = c; },
					cancel() { owner.postMessage({ t: "cancel" }); ctrl = null; end(); },
				});
			} else {
				end();
			}
			clearTimeout(timer);
			settle(new Response(stream, { status: d.status, statusText: d.statusText, headers }));
		}
	});
}
