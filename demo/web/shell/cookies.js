// SPDX-License-Identifier: MIT
// A small cookie jar for the relay: the browser cannot hold cookies for
// responses a Service Worker builds, so the shell keeps them (one origin, so
// Domain is ignored; Path, Expires and Max-Age are honoured; HttpOnly cookies
// stay out of reach of the apps' JavaScript because they never reach
// document.cookie).

export class CookieJar {
	/** @param {Storage | null} storage  @param {string} key */
	constructor(storage, key) {
		this.storage = storage;
		this.key = key;
		/** @type {{name:string,value:string,path:string,expires:number|null}[]} */
		this.cookies = [];
		try { this.cookies = JSON.parse(storage?.getItem(key) ?? "[]"); } catch { this.cookies = []; }
	}

	save() { try { this.storage?.setItem(this.key, JSON.stringify(this.cookies)); } catch { /* quota */ } }

	/** Default path per RFC 6265 5.1.4: the request path up to its last "/". */
	static defaultPath(requestPath) {
		if (!requestPath.startsWith("/")) return "/";
		const i = requestPath.lastIndexOf("/");
		return i <= 0 ? "/" : requestPath.slice(0, i);
	}

	static pathMatches(requestPath, cookiePath) {
		if (requestPath === cookiePath) return true;
		if (!requestPath.startsWith(cookiePath)) return false;
		return cookiePath.endsWith("/") || requestPath[cookiePath.length] === "/";
	}

	/** Store Set-Cookie header values received for requestPath. */
	store(setCookies, requestPath, now = Date.now()) {
		for (const raw of setCookies) {
			const [pair, ...attrs] = raw.split(";");
			const eq = pair.indexOf("=");
			if (eq <= 0) continue;
			const name = pair.slice(0, eq).trim(), value = pair.slice(eq + 1).trim();
			let path = null, expires = null, maxAge = null;
			for (const a of attrs) {
				const i = a.indexOf("=");
				const k = (i < 0 ? a : a.slice(0, i)).trim().toLowerCase();
				const v = i < 0 ? "" : a.slice(i + 1).trim();
				if (k === "path" && v.startsWith("/")) path = v;
				else if (k === "expires") { const t = Date.parse(v); if (!Number.isNaN(t)) expires = t; }
				else if (k === "max-age" && /^-?\d+$/.test(v)) maxAge = Number(v);
			}
			if (maxAge !== null) expires = now + maxAge * 1000;
			path ??= CookieJar.defaultPath(requestPath);
			this.cookies = this.cookies.filter((c) => !(c.name === name && c.path === path));
			if (expires === null || expires > now) this.cookies.push({ name, value, path, expires });
		}
		this.save();
	}

	/** The Cookie header value for a request to requestPath ("" if none). */
	header(requestPath, now = Date.now()) {
		const live = this.cookies.filter((c) => c.expires === null || c.expires > now);
		if (live.length !== this.cookies.length) { this.cookies = live; this.save(); }
		return live
			.filter((c) => CookieJar.pathMatches(requestPath, c.path))
			.sort((a, b) => b.path.length - a.path.length)
			.map((c) => `${c.name}=${c.value}`)
			.join("; ");
	}
}
