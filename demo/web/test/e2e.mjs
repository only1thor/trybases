// End-to-end check of the demo in headless Chromium (never the user's browser):
// boot -> bases UI in the iframe -> install marki -> /s/marki/ in the iframe
// and in a second tab -> cookie bridge -> asleep page once the shell is closed.
//   node demo/web/test/e2e.mjs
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
	shell.on("console", (m) => { if (/error|fail/i.test(m.text())) console.log(`  [shell console] ${m.text()}`); });
	const t0 = Date.now();
	await shell.goto(`${origin}/shell/`);
	await shell.waitForFunction(() => ["ready", "failed"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	const demo = await shell.evaluate(() => ({ state: basesDemo.state, timings: basesDemo.timings, error: basesDemo.error }));
	check("boot to ready", demo.state === "ready", `${((Date.now() - t0) / 1000).toFixed(1)}s ${JSON.stringify(demo.timings)} ${demo.error ?? ""}`);
	if (demo.state !== "ready") throw new Error(await shell.textContent("#log"));
	check("cross-origin isolated", await shell.evaluate(() => crossOriginIsolated));

	const frame = await (await shell.$("#app")).contentFrame();
	await frame.waitForURL(/^http:\/\/localhost:\d+\//, { timeout: 60000 });
	await frame.waitForLoadState("load");
	const frameURL = frame.url(), frameTitle = await frame.title();
	check("bases UI in iframe via relay", /bases/i.test(frameTitle) || /login/.test(frameURL), `${frameURL} "${frameTitle}"`);

	const inst = await shell.evaluate(() => basesDemo.exec("echo | bases --config /etc/bases.yaml install /srv/basefiles/marki 2>&1"));
	check("install marki (CLI in guest)", inst.exitCode === 0, inst.stdout.trim().split("\n").pop());

	await frame.goto(`${origin}/s/marki/`);
	check("marki in iframe", /Welcome to your wiki/.test(await frame.content()), await frame.title());
	const html = await frame.content();
	check("marki CSS urls rewritten in the browser", html.includes("url('/s/marki/static/fonts/") && !html.includes("url('/static/"), (html.match(/url\('[^']*/) ?? ["none"])[0]);
	const fontsLoaded = await frame.evaluate(async () => { await document.fonts.ready; return [...document.fonts].filter((f) => f.status === "loaded").length; });
	check("marki web fonts load through the relay", fontsLoaded > 0, `${fontsLoaded} loaded`);

	const tab2 = await ctx.newPage();
	const resp = await tab2.goto(`${origin}/s/marki/`);
	const fontOK = await tab2.evaluate(async () => (await fetch("/s/marki/static/fonts/LibreCaslonText-Regular.woff2")).status);
	check("marki in second tab", resp.status() === 200 && /Welcome to your wiki/.test(await tab2.content()), `status ${resp.status()}`);
	check("asset through relay from second tab", fontOK === 200, `status ${fontOK}`);

	const cookies = await shell.evaluate(() => localStorage.getItem("bases-demo-cookies"));
	check("cookie bridge stored bases cookies", !!cookies && cookies !== "[]", cookies ?? "none");

	await shell.close();
	await new Promise((r) => setTimeout(r, 500));
	const asleep = await tab2.goto(`${origin}/s/marki/`);
	check("asleep page when shell is closed", asleep.status() === 503 && /asleep/.test(await tab2.content()), `status ${asleep.status()}`);

	if (process.env.SITE) {
		// A first visit (no Service Worker yet) to a deep link lands on the shell.
		const fresh = await (await browser.newContext()).newPage();
		await fresh.goto(`${origin}/s/marki/`);
		await fresh.waitForURL(`${origin}/shell/`, { timeout: 10000 }).catch(() => {});
		check("first visit to a deep link opens the shell", fresh.url() === `${origin}/shell/`, fresh.url());
	}
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
