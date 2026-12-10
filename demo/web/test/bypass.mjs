// A bases page request that skips the Service Worker (Firefox devtools'
// "Disable HTTP cache", a hard reload) reaches the static host. The host's
// fallback page reloads it once through the worker; if it is skipped again,
// it explains instead of looping. Chromium's CDP switch stands in for the
// skip. Headless Chromium only.
//   node demo/web/test/bypass.mjs
import { launch } from "./browser.mjs";
import { startServer } from "../server.mjs";

const results = [];
const check = (name, ok, detail = "") => { results.push({ name, ok }); console.log(`${ok ? "PASS" : "FAIL"}: ${name}${detail ? ` — ${detail}` : ""}`); };

const server = await startServer(0);
const origin = `http://localhost:${server.address().port}`;
const browser = await launch();
try {
	const ctx = await browser.newContext();
	const shell = await ctx.newPage();
	await shell.goto(`${origin}/shell/`);
	await shell.waitForFunction(() => ["ready", "failed"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	if (await shell.evaluate(() => basesDemo.state) !== "ready") throw new Error(await shell.textContent("#log"));
	const frame = () => shell.frames().find((f) => f.parentFrame() === shell.mainFrame());
	await frame().waitForSelector("#passkeyBtn", { timeout: 60000 });
	const cdp = await ctx.newCDPSession(shell);
	await cdp.send("Network.enable");
	const bypass = (on) => cdp.send("Network.setBypassServiceWorker", { bypass: on });
	let fallbacks = 0;
	shell.on("response", (r) => { if (r.request().isNavigationRequest() && r.status() === 404 && !r.fromServiceWorker()) fallbacks++; });

	// Skipped once (the case seen in Firefox): the retry goes through the worker.
	await bypass(true);
	const first = new Promise((ok) => shell.on("response", function f(r) {
		if (r.request().isNavigationRequest() && !r.fromServiceWorker()) { shell.off("response", f); bypass(false).then(ok); }
	}));
	await shell.evaluate(() => { document.getElementById("app").src = "/services"; });
	await first;
	await frame().waitForSelector("#passkeyBtn", { timeout: 30000 }).catch(() => {});
	check("skipped once: reloaded through the worker to bases", !!(await frame().$("#passkeyBtn")) && fallbacks === 1, `${frame().url()}, fallback pages: ${fallbacks}`);

	// Skipped every time: explain after one retry, no loop.
	fallbacks = 0;
	await bypass(true);
	await shell.evaluate(() => { document.getElementById("app").src = "/services"; });
	await frame().waitForSelector("text=did not reach your server", { timeout: 30000 }).catch(() => {});
	await new Promise((r) => setTimeout(r, 2000));
	check("skipped every time: explains after one retry", /did not reach your server/.test(await frame().content()) && fallbacks === 2, `fallback pages: ${fallbacks}`);
	await bypass(false);
	await frame().click("text=Try again");
	await frame().waitForSelector("#passkeyBtn", { timeout: 30000 }).catch(() => {});
	check("Try again reaches bases once the worker is back", !!(await frame().$("#passkeyBtn")), frame().url());

	// A first visit to a deep link (no worker yet) still lands on the shell.
	const fresh = await (await browser.newContext()).newPage();
	await fresh.goto(`${origin}/s/marki/`);
	await fresh.waitForURL(`${origin}/shell/`, { timeout: 10000 }).catch(() => {});
	check("first visit to a deep link opens the shell", fresh.url() === `${origin}/shell/`, fresh.url());
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
