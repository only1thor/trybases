// SPDX-License-Identifier: MIT
// bases' passkey pages (register, login) run in a popup window instead of the
// frame: password-manager extensions (Bitwarden, for one) refuse WebAuthn in
// a frame ("Invalid 'sameOriginWithAncestors' value"). The popup is a normal
// page of this origin, served through the relay like the frame; the shell
// closes it once bases has moved past the auth pages and reloads the frame.

const AUTH = /^\/(login|register)(\/|$)/;

/** True when the frame shows one of bases' sign-in or sign-up pages. */
export function isAuthPath(path) {
	return AUTH.test(path);
}

/**
 * Open bases' auth page in a popup. Call from a click handler (popups need
 * the user's gesture); getPath may be async (the invite is made after the
 * click). Resolves when the popup is done or closed.
 * @param {HTMLIFrameElement} frame  reloaded afterwards
 * @param {() => string | Promise<string>} getPath  e.g. "/login"
 */
export async function authPopup(frame, getPath) {
	const w = window.open("", "bases-auth", "popup,width=520,height=760");
	if (!w) throw new Error("the browser blocked the sign-in window: allow popups for this site");
	let path;
	try { path = await getPath(); } catch (err) { w.close(); throw err; }
	w.location.href = path;
	w.focus();
	await new Promise((resolve) => {
		const t = setInterval(() => {
			let p = "";
			try {
				if (w.closed) { clearInterval(t); resolve(); return; }
				if (w.document.readyState !== "complete") return;
				p = w.location.pathname;
			} catch { return; }
			// "blank" until the navigation commits; then wait to leave the auth pages.
			if (p.startsWith("/") && !AUTH.test(p)) { clearInterval(t); w.close(); resolve(); }
		}, 400);
	});
	frame.src = "/";
}

/** Where a sign-in popup should start: the frame's login page (it carries bases' request id), else "/" (bases redirects to it). */
export function signInPath(frame) {
	try {
		const l = frame.contentWindow.location;
		if (isAuthPath(l.pathname)) return l.pathname + l.search;
	} catch { /* not loaded */ }
	return "/";
}
