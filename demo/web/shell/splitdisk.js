// SPDX-License-Identifier: MIT
// Read a disk image that was split into chunk files (demo/split-image.mjs) as
// if it were one file served with HTTP Range support, which is what the
// unkernel SDK's HTTP disk expects: GET + "Range: bytes=a-b" -> 206 with
// Content-Range and a stable ETag.

/** A fetch-like function answering Range requests for the split image whose manifest is at manifestUrl. */
export function splitFetch(manifestUrl, fetchImpl = globalThis.fetch.bind(globalThis)) {
	let manifest = null;
	const base = new URL(manifestUrl, globalThis.location?.href ?? "http://localhost/");
	const load = () => (manifest ??= fetchImpl(base.href, { cache: "no-cache" }).then((r) => {
		if (!r.ok) throw new Error(`${base.pathname}: HTTP ${r.status}`);
		return r.json();
	}).catch((e) => { manifest = null; throw e; }));

	return async (request) => {
		const m = await load();
		const range = /^bytes=(\d+)-(\d*)$/.exec(request.headers.get("range") ?? "");
		const headers = { "content-type": "application/octet-stream", "accept-ranges": "bytes", etag: `"${m.version}"` };
		if (!range) return new Response("split image: Range requests only", { status: 416, headers });
		const start = Number(range[1]);
		const end = Math.min(range[2] === "" ? m.size - 1 : Number(range[2]), m.size - 1);
		if (start > end) return new Response(null, { status: 416, headers: { ...headers, "content-range": `bytes */${m.size}` } });
		const parts = [];
		for (let i = Math.floor(start / m.chunkSize); i <= Math.floor(end / m.chunkSize); i++) {
			const lo = Math.max(start, i * m.chunkSize) - i * m.chunkSize;
			const hi = Math.min(end, (i + 1) * m.chunkSize - 1) - i * m.chunkSize;
			if (m.chunks[i] === null) { parts.push(Promise.resolve(new Uint8Array(hi - lo + 1))); continue; }
			const url = new URL(m.chunks[i], base).href;
			parts.push(fetchImpl(url, { headers: { range: `bytes=${lo}-${hi}` }, signal: request.signal }).then(async (r) => {
				if (r.status === 206) return new Uint8Array(await r.arrayBuffer());
				if (r.status === 200) return new Uint8Array(await r.arrayBuffer()).subarray(lo, hi + 1);
				throw new Error(`${url}: HTTP ${r.status}`);
			}));
		}
		const bufs = await Promise.all(parts);
		const body = new Uint8Array(end - start + 1);
		let off = 0;
		for (const b of bufs) { body.set(b, off); off += b.length; }
		if (off !== body.length) throw new Error(`split image: got ${off} bytes for ${start}-${end}`);
		return new Response(body, { status: 206, headers: { ...headers, "content-range": `bytes ${start}-${end}/${m.size}`, "content-length": String(body.length) } });
	};
}

/** Route this page's fetch() of imageUrl (as the SDK does it) to the split image. */
export function installSplitFetch(imageUrl, manifestUrl) {
	const target = new URL(imageUrl, location.href).href;
	const read = splitFetch(manifestUrl);
	const orig = globalThis.fetch.bind(globalThis);
	globalThis.fetch = (input, init) => {
		// Decide without building a Request, which would consume a streamed body.
		const url = input instanceof Request ? input.url : new URL(String(input), location.href).href;
		const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
		if (url !== target || method !== "GET") return orig(input, init);
		const headers = new Headers(init?.headers ?? (input instanceof Request ? input.headers : undefined));
		return read(new Request(target, { headers, signal: init?.signal ?? (input instanceof Request ? input.signal : undefined) }));
	};
}
