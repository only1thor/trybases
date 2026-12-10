// SPDX-License-Identifier: MIT
// Browser gaps the unkernel SDK trips over. Import before the SDK.
//
// Request.prototype.body: the SDK's vm.fetch() sends a request body only when
// `request.body` is truthy. Firefox has no Request.prototype.body, so every
// relayed POST went to the guest with Content-Length: 0 (bases saw EOF on
// /register). Polyfill it from a clone, which leaves the original unread for
// the SDK's own arrayBuffer() call.
if (typeof Request !== "undefined" && !("body" in Request.prototype)) {
	Object.defineProperty(Request.prototype, "body", {
		configurable: true,
		get() {
			if (this.method === "GET" || this.method === "HEAD") return null;
			const copy = this.clone();
			return new ReadableStream({
				async start(ctrl) {
					const bytes = new Uint8Array(await copy.arrayBuffer());
					if (bytes.length) ctrl.enqueue(bytes);
					ctrl.close();
				},
			});
		},
	});
	console.log("[compat] polyfilled Request.prototype.body");
}
