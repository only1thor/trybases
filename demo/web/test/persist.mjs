// State across reloads, the one-tab lock and Reset, in headless Chromium.
//   node demo/web/test/persist.mjs
import { chromium } from "../../../.tools/pw/node_modules/playwright-core/index.mjs";
import { startServer } from "../server.mjs";

const CHROME = new URL("../../../.tools/bin/chrome-headless", import.meta.url).pathname;
const results = [];
const check = (name, ok, detail = "") => { results.push({ name, ok }); console.log(`${ok ? "PASS" : "FAIL"}: ${name}${detail ? ` — ${detail}` : ""}`); };
const ready = async (page) => {
	await page.waitForFunction(() => ["ready", "failed", "follower"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	return page.evaluate(() => ({ state: basesDemo.state, timings: basesDemo.timings, log: document.getElementById("log").textContent }));
};
const poll = async (fn, ms = 60000) => { const end = Date.now() + ms; for (;;) { const v = await fn(); if (v || Date.now() > end) return v; await new Promise((r) => setTimeout(r, 500)); } };

const server = await startServer(0);
const origin = `http://localhost:${server.address().port}`;
const browser = await chromium.launch({ executablePath: CHROME, args: ["--no-sandbox"] });
try {
	const ctx = await browser.newContext();
	const shell = await ctx.newPage();
	shell.on("dialog", (d) => d.accept());
	await shell.goto(`${origin}/shell/`);
	let s = await ready(shell);
	check("first boot uses the persistent disk", s.state === "ready" && /state on the persistent disk/.test(s.log), JSON.stringify(s.timings));

	// Sign up with a virtual passkey, install marki.
	const tab = await ctx.newPage();
	const cdp = await ctx.newCDPSession(tab);
	await cdp.send("WebAuthn.enable");
	await cdp.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
	const invite = (await shell.evaluate(() => basesDemo.exec("bases --config /etc/bases.yaml invite"))).stdout.trim();
	await tab.goto(invite);
	await tab.fill("#username", "demo");
	await tab.fill("#email", "demo@example.com");
	await tab.click("#passkeyBtn");
	await tab.waitForURL((u) => u.pathname === "/login", { timeout: 60000 });
	await tab.click("#passkeyBtn");
	await tab.waitForURL((u) => u.pathname !== "/login", { timeout: 60000 });
	const inst = await shell.evaluate(() => basesDemo.exec("echo | bases --config /etc/bases.yaml install /srv/basefiles/marki"));
	check("marki installed", inst.exitCode === 0);
	await new Promise((r) => setTimeout(r, 4000)); // let the disk flush to IndexedDB

	// Reload the shell: the guest reboots from the saved disk.
	await shell.reload();
	s = await ready(shell);
	check("reload boots again", s.state === "ready", JSON.stringify(s.timings));
	check("no reinstall of packages or image on reboot", !/installing runtime packages|unpacking container image/.test(s.log));
	const home = await tab.goto(`${origin}/`);
	check("still signed in after reload", home.status() === 200 && new URL(tab.url()).pathname === "/", new URL(tab.url()).pathname);
	const marki = await poll(async () => { const r = await tab.goto(`${origin}/s/marki/`); return r.status() === 200 && /Welcome to your wiki/.test(await tab.content()); });
	check("marki resumed after reload", !!marki, (await shell.evaluate(() => basesDemo.logs(5))).split("\n").filter((l) => /resume/.test(l)).join(" | "));

	// A second shell tab defers to the first.
	const shell2 = await ctx.newPage();
	await shell2.goto(`${origin}/shell/`);
	const s2 = await ready(shell2);
	check("second shell tab follows instead of booting", s2.state === "follower");
	const f2 = await (await shell2.$("#app")).contentFrame();
	await f2.waitForURL(/^http:\/\/localhost:\d+\/(?!shell)/, { timeout: 60000 });
	check("follower tab shows the running server", /bases/.test(await f2.title()), await f2.title());
	await shell2.close();

	// Reset: a clean server.
	await shell.click("#reset");
	s = await ready(shell);
	check("reset boots a fresh server", s.state === "ready" && /server reset: deleted/.test(s.log) && /unpacking container image/.test(s.log));
	await tab.goto(`${origin}/`);
	check("signed out after reset", /^\/(login|auth)/.test(new URL(tab.url()).pathname), new URL(tab.url()).pathname);
	const gone = await tab.goto(`${origin}/s/marki/`);
	check("marki gone after reset", gone.status() === 404, `status ${gone.status()}`);
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
