// SPDX-License-Identifier: MIT
// Dev server for the bases-in-a-tab demo: static files with Range support and
// cross-origin isolation headers (COOP same-origin, COEP require-corp), as the
// production host must send them. Everything the Service Worker does not take
// (before it is installed) falls through to the shell.
//
//   node demo/web/server.mjs [port]      (default 8000; 0 picks a free port)
import { createReadStream, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const here = fileURLToPath(new URL(".", import.meta.url));
const repo = resolve(here, "../..");
const release = join(repo, "vendor/unkernel-release/v0.3.0-261208-e33fa0c");

/** URL prefix -> directory (or file). */
const mounts = [
	["/shell/", join(here, "shell")],
	["/sdk/", join(repo, ".cache/demo/sdk/package/dist")],
	["/img/alpine.erofs", join(release, "alpine.erofs")],
	// The payload only as chunk files (as on GitHub Pages), never whole.
	["/img/payload.json", join(repo, ".cache/demo/img/payload.json")],
	["/img/payload/", join(repo, ".cache/demo/img/payload")],
	["/sw.js", join(here, "sw.js")],
];

const types = {
	".html": "text/html; charset=utf-8", ".js": "text/javascript", ".mjs": "text/javascript",
	".css": "text/css", ".wasm": "application/wasm", ".json": "application/json",
};

function resolvePath(pathname) {
	for (const [prefix, target] of mounts) {
		if (pathname === prefix) return target.endsWith(sep) || !extname(target) && !prefix.endsWith("/") ? target : target;
		if (prefix.endsWith("/") && pathname.startsWith(prefix)) {
			const p = normalize(join(target, pathname.slice(prefix.length)));
			return p.startsWith(target) ? p : null;
		}
	}
	return null;
}

export function startServer(port = 8000) {
	const server = createServer((req, res) => {
		const url = new URL(req.url, "http://x");
		let path = url.pathname;
		if (path === "/" || path === "/shell") path = "/shell/";
		if (path.endsWith("/")) path += "index.html";
		const file = resolvePath(path);
		const headers = {
			"Cross-Origin-Opener-Policy": "same-origin",
			"Cross-Origin-Embedder-Policy": "require-corp",
			"Cross-Origin-Resource-Policy": "same-origin",
			"Cache-Control": "no-store",
		};
		let st;
		try { st = file && statSync(file); } catch { st = null; }
		if (!st || !st.isFile()) {
			res.writeHead(404, { ...headers, "Content-Type": "text/plain" });
			res.end(`not found: ${url.pathname}\n`);
			return;
		}
		headers["Content-Type"] = types[extname(file)] ?? "application/octet-stream";
		headers["Accept-Ranges"] = "bytes";
		if (url.pathname === "/sw.js") headers["Service-Worker-Allowed"] = "/";
		const range = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
		if (range) {
			let start = range[1] === "" ? st.size - Number(range[2]) : Number(range[1]);
			let end = range[1] !== "" && range[2] !== "" ? Number(range[2]) : st.size - 1;
			end = Math.min(end, st.size - 1);
			if (start > end || start < 0) {
				res.writeHead(416, { ...headers, "Content-Range": `bytes */${st.size}` });
				res.end();
				return;
			}
			res.writeHead(206, { ...headers, "Content-Range": `bytes ${start}-${end}/${st.size}`, "Content-Length": end - start + 1 });
			if (req.method === "HEAD") return res.end();
			createReadStream(file, { start, end }).pipe(res);
			return;
		}
		res.writeHead(200, { ...headers, "Content-Length": st.size });
		if (req.method === "HEAD") return res.end();
		createReadStream(file).pipe(res);
	});
	return new Promise((ok) => server.listen(port, "127.0.0.1", () => ok(server)));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
	const s = await startServer(Number(process.argv[2] ?? 8000));
	console.log(`http://127.0.0.1:${s.address().port}/shell/`);
}
