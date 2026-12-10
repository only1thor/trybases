// SPDX-License-Identifier: MIT
// The "getting started" bar above the bases frame: walks a new visitor
// through the first account (invite link + passkey), installing a bundled
// app, and opening it. It reads the server's state with a hidden bases
// command and the frame's location (same origin), and drives the frame.
// Passkey steps run in a popup (auth.js).
import { authPopup, isAuthPath, signInPath } from "/shell/auth.js";

const HIDDEN_KEY = "bases-demo-guide-hidden";
const STEPS = ["account", "app", "open"];
/** The bundled app the guide suggests. */
const APP = "marki";

/**
 * @param {object} o
 * @param {(script: string) => Promise<{stdout: string, exitCode: number}>} o.exec  run a shell command in the guest
 * @param {HTMLIFrameElement} o.frame  the bases frame
 */
export function startGuide({ exec, frame }) {
	const $ = (id) => document.getElementById(id);
	const bar = $("guide"), hint = $("guide-hint"), action = $("guide-action");
	let onAction = null, poll = 0, busy = false, again = false, fillApp = false;
	const state = (window.basesDemo.guide = { step: "", users: 0, services: [] });

	if (localStorage.getItem(HIDDEN_KEY) === "1") return;
	bar.hidden = false;
	$("guide-close").addEventListener("click", () => {
		localStorage.setItem(HIDDEN_KEY, "1");
		bar.hidden = true;
		clearInterval(poll);
	});
	action.addEventListener("click", async () => {
		if (!onAction) return;
		action.disabled = true;
		try { await onAction(); refresh(); } catch (err) { hint.textContent = `That did not work: ${err.message ?? err}`; }
		finally { action.disabled = false; }
	});
	frame.addEventListener("load", () => { if (fillApp) prefillInstall(); refresh(); });

	function framePath() {
		try { return frame.contentWindow.location.pathname; } catch { return ""; }
	}

	/** On the install page: enter the app's name and ask for the preview. */
	function prefillInstall() {
		fillApp = false;
		const doc = frame.contentDocument;
		const src = doc?.getElementById("source");
		if (!src) return;
		src.value = APP;
		const preview = [...doc.querySelectorAll("button")].find((b) => /preview/i.test(b.textContent));
		preview?.click();
	}

	function show(step, text, label, fn) {
		state.step = step;
		const at = STEPS.indexOf(step);
		for (const li of bar.querySelectorAll("li")) {
			const i = STEPS.indexOf(li.dataset.step);
			li.className = i < at || step === "done" ? "done" : i === at ? "now" : "";
		}
		hint.textContent = text;
		action.hidden = !label;
		action.textContent = label ?? "";
		onAction = fn ?? null;
	}

	async function refresh() {
		if (busy) { again = true; return; }
		busy = true;
		try {
			const r = await exec("bases --config /etc/bases.yaml __demo-status");
			if (r.exitCode !== 0) return;
			const st = JSON.parse(r.stdout);
			state.users = st.users;
			state.services = st.services;
			render(st, framePath());
		} catch { /* the next frame load or poll tries again */ }
		finally {
			busy = false;
			if (again) { again = false; refresh(); }
		}
	}

	function render(st, path) {
		clearInterval(poll); poll = 0;
		if (st.users === 0) {
			return show("account", "Your server has no users yet. A window opens where you pick a username and save a passkey.",
				"Create first account", () => authPopup(frame, async () => {
					const r = await exec("bases --config /etc/bases.yaml invite");
					const url = r.stdout.trim();
					if (r.exitCode !== 0 || !url) throw new Error("no invite link");
					return new URL(url).pathname + new URL(url).search;
				}));
		}
		if (isAuthPath(path) || !path) {
			return show("account", "Sign in with the passkey you saved (it opens in a window).",
				"Sign in", () => authPopup(frame, () => signInPath(frame)));
		}
		const svc = st.services.find((s) => s.name === APP) ?? st.services[0];
		if (!svc) {
			if (path.startsWith("/install")) {
				// The install runs in the frame (HTMX, no page load): watch for it.
				poll = setInterval(refresh, 3000);
				return show("app", `Check what ${APP} will run, then press Install. It takes a few seconds.`);
			}
			return show("app", `You're in. Now add an app: ${APP} is a small wiki bundled with this demo.`,
				`Add ${APP}`, () => { fillApp = true; frame.src = "/install"; });
		}
		if (!path.startsWith(`/s/${svc.name}/`)) {
			return show("open", `${svc.name} is installed (${svc.status}). Open it here, or from the services list.`,
				`Open ${svc.name}`, () => { frame.src = `/s/${svc.name}/`; });
		}
		show("done", `That's ${svc.name}, served from the Linux running in this tab. Reload the page: your server and account are still here.`);
	}

	refresh();
	return { refresh };
}
