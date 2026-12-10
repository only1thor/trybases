// SPDX-License-Identifier: MIT
// Split a disk image into fixed-size chunk files for static hosts with a
// per-file size limit (GitHub Pages: 100 MB). All-zero chunks get no file.
//   node demo/split-image.mjs IMAGE OUTDIR NAME [CHUNK_MIB]
// writes OUTDIR/NAME.json and OUTDIR/NAME/<version>/<i>.bin; the page reads
// it back with demo/web/shell/splitdisk.js.
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export function splitImage(image, outDir, name, chunkSize = 32 << 20) {
	const buf = readFileSync(image);
	const version = createHash("sha256").update(buf).digest("hex").slice(0, 16);
	const dir = join(outDir, name);
	rmSync(dir, { recursive: true, force: true });
	mkdirSync(join(dir, version), { recursive: true });
	const chunks = [];
	for (let off = 0, i = 0; off < buf.length; off += chunkSize, i++) {
		const part = buf.subarray(off, Math.min(off + chunkSize, buf.length));
		if (part.every((b) => b === 0)) { chunks.push(null); continue; }
		const file = `${name}/${version}/${i}.bin`;
		writeFileSync(join(outDir, file), part);
		chunks.push(file);
	}
	const manifest = { size: buf.length, chunkSize, version, chunks };
	writeFileSync(join(outDir, `${name}.json`), JSON.stringify(manifest, null, "\t") + "\n");
	return manifest;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
	const [image, outDir, name, mib] = process.argv.slice(2);
	const m = splitImage(image, outDir, name, (Number(mib) || 32) << 20);
	const files = m.chunks.filter(Boolean).length;
	console.log(`${name}: ${(m.size / 2 ** 20).toFixed(0)} MiB -> ${files} chunk files of <= ${m.chunkSize >> 20} MiB (${m.chunks.length - files} all-zero skipped), version ${m.version}`);
}
