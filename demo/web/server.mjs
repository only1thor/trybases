// SPDX-License-Identifier: MIT
// Dev server for the bases-in-a-tab demo: static files with Range support and
// cross-origin isolation headers (COOP same-origin, COEP require-corp), as the
// production host must send them. Everything the Service Worker does not take
// (before it is installed) falls through to the shell.
//
//   node demo/web/server.mjs [port]      (default 8000; 0 picks a free port)
//   SITE=.cache/site node demo/web/server.mjs
//       serve the built site (demo/build-site.sh) the way GitHub Pages does:
//       / is index.html, unknown paths get 404.html
//   NO_COI=1 ...   no COOP/COEP/CORP headers (like plain GitHub Pages): the
//       Service Worker must add them
import { createReadStream, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const here = fileURLToPath(new URL(".", import.meta.url));
const repo = resolve(here, "../..");
const release = join(repo, "vendor/unkernel-release/v0.3.0-261208-e33fa0c");

/** URL prefix -> directory (or file), for serving straight from the tree. */
const fallback = join(here, "fallback.html");
const devMounts = [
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

function resolvePath(mounts, pathname) {
	for (const [prefix, target] of mounts) {
		if (pathname === prefix) return target;
		if (prefix.endsWith("/") && pathname.startsWith(prefix)) {
			const p = normalize(join(target, pathname.slice(prefix.length)));
			return p === target || p.startsWith(target + sep) ? p : null;
		}
	}
	return null;
}

function statFile(file) {
	try { const st = file && statSync(file); return st?.isFile() ? st : null; } catch { return null; }
}

export function startServer(port = 8000, { site = process.env.SITE, coi = !process.env.NO_COI } = {}) {
	const root = site ? resolve(repo, site) : null;
	const mounts = root ? [["/", root]] : devMounts;
	const server = createServer((req, res) => {
		const url = new URL(req.url, "http://x");
		let path = url.pathname;
		if (!root && path === "/shell") path = "/shell/";
		if (path.endsWith("/")) path += "index.html";
		let file = resolvePath(mounts, path);
		let status = 200;
		const headers = coi ? {
			"Cross-Origin-Opener-Policy": "same-origin",
			"Cross-Origin-Embedder-Policy": "require-corp",
			"Cross-Origin-Resource-Policy": "same-origin",
			"Cache-Control": "no-store",
		} : { "Cache-Control": "no-store" };
		let st = statFile(file);
		if (!st && !root && !/^\/(shell|sdk|img)\//.test(url.pathname)) {
			// The server in the tab owns this path; we only see it when the worker was skipped.
			file = fallback; st = statFile(file); status = 404;
		}
		if (!st && root) {
			// GitHub Pages: a directory without its slash redirects; else 404.html.
			if (statFile(join(root, path, "index.html"))) {
				res.writeHead(301, { ...headers, Location: `${url.pathname}/` });
				return res.end();
			}
			file = join(root, "404.html"); st = statFile(file); status = 404;
		}
		if (!st) {
			res.writeHead(404, { ...headers, "Content-Type": "text/plain" });
			res.end(`not found: ${url.pathname}\n`);
			return;
		}
		headers["Content-Type"] = types[extname(file)] ?? "application/octet-stream";
		headers["Accept-Ranges"] = "bytes";
		if (!root && url.pathname === "/sw.js") headers["Service-Worker-Allowed"] = "/";
		const range = status === 200 && /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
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
		res.writeHead(status, { ...headers, "Content-Length": st.size });
		if (req.method === "HEAD") return res.end();
		createReadStream(file).pipe(res);
	});
	return new Promise((ok) => server.listen(port, "127.0.0.1", () => ok(server)));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
	const s = await startServer(Number(process.argv[2] ?? 8000));
	console.log(`http://localhost:${s.address().port}/shell/${process.env.SITE ? ` (site: ${process.env.SITE})` : ""}`);
}
