// node --test demo/web/test/splitdisk.test.mjs
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { splitImage } from "../../split-image.mjs";
import { splitFetch } from "../shell/splitdisk.js";

/** A fake origin serving the split files with Range support (like Pages). */
function fakeFetch(root, counter) {
	return async (url, init = {}) => {
		const path = new URL(url, "http://x").pathname.replace(/^\/img\//, "");
		counter.n++;
		let buf;
		try { buf = readFileSync(join(root, path)); } catch { return new Response("nope", { status: 404 }); }
		const range = /^bytes=(\d+)-(\d+)$/.exec(new Headers(init.headers).get("range") ?? "");
		if (!range) return new Response(buf, { status: 200 });
		const [s, e] = [Number(range[1]), Math.min(Number(range[2]), buf.length - 1)];
		return new Response(buf.subarray(s, e + 1), { status: 206, headers: { "content-range": `bytes ${s}-${e}/${buf.length}` } });
	};
}

test("ranges across chunks, zero chunks and the end match the original image", async () => {
	const dir = mkdtempSync(join(tmpdir(), "split-"));
	const chunk = 1024;
	const img = new Uint8Array(chunk * 5 + 300);
	for (let i = 0; i < img.length; i++) img[i] = (i * 7 + 3) & 255;
	img.fill(0, chunk * 2, chunk * 3); // an all-zero chunk: no file for it
	writeFileSync(join(dir, "src.img"), img);
	const m = splitImage(join(dir, "src.img"), join(dir, "out"), "disk", chunk);
	assert.equal(m.size, img.length);
	assert.equal(m.chunks[2], null);
	const counter = { n: 0 };
	const fetchRange = splitFetch("/img/disk.json", fakeFetch(join(dir, "out"), counter));
	for (const [s, e] of [[0, 99], [chunk - 10, chunk + 10], [chunk * 2 - 5, chunk * 3 + 5], [chunk, chunk * 4 - 1], [img.length - 50, img.length + 500], [0, img.length - 1]]) {
		const r = await fetchRange(new Request("http://x/img/disk.ext4", { headers: { range: `bytes=${s}-${e}` } }));
		const end = Math.min(e, img.length - 1);
		assert.equal(r.status, 206);
		assert.equal(r.headers.get("content-range"), `bytes ${s}-${end}/${img.length}`);
		assert.ok(r.headers.get("etag"));
		assert.deepEqual(new Uint8Array(await r.arrayBuffer()), img.subarray(s, end + 1), `range ${s}-${e}`);
	}
	const bad = await fetchRange(new Request("http://x/img/disk.ext4", { headers: { range: `bytes=${img.length}-${img.length + 5}` } }));
	assert.equal(bad.status, 416);
});
