// The getting-started guide, driven like a new visitor: only the guide's
// button and the bases frame (invite -> passkey -> sign in -> add marki ->
// open it). Headless Chromium with a CDP virtual authenticator.
//   node demo/web/test/guide.mjs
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
	const cdp = await ctx.newCDPSession(shell);
	await cdp.send("WebAuthn.enable");
	await cdp.send("WebAuthn.addVirtualAuthenticator", { options: {
		protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true,
		isUserVerified: true, automaticPresenceSimulation: true } });

	await shell.goto(`${origin}/shell/`);
	await shell.waitForFunction(() => ["ready", "failed"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	if (await shell.evaluate(() => basesDemo.state) !== "ready") throw new Error(await shell.textContent("#log"));

	const step = () => shell.evaluate(() => basesDemo.guide?.step);
	const waitStep = (s, ms = 60000) => shell.waitForFunction((s) => basesDemo.guide?.step === s, s, { timeout: ms }).then(() => true, () => false);
	const frame = () => shell.frames().find((f) => f.parentFrame() === shell.mainFrame());

	check("guide starts at the account step", await waitStep("account"), await shell.textContent("#guide-hint"));
	check("guide offers an invite link", await shell.isVisible("#guide-action") && /invite/i.test(await shell.textContent("#guide-action")));
	await shell.click("#guide-action");
	await frame().waitForURL(/\/register\?token=/, { timeout: 30000 });
	await frame().waitForSelector("#passkeyBtn");
	check("invite opens the register page in the frame", true, new URL(frame().url()).pathname);

	if (await frame().$("#username")) { await frame().fill("#username", "demo"); await frame().fill("#email", "demo@example.com"); }
	await frame().click("#passkeyBtn");
	await frame().waitForURL((u) => !u.pathname.startsWith("/register"), { timeout: 60000 });
	if (new URL(frame().url()).pathname === "/login") {
		await shell.waitForFunction(() => /Sign in/.test(document.getElementById("guide-hint").textContent), null, { timeout: 15000 }).catch(() => {});
		check("guide asks to sign in", /Sign in/.test(await shell.textContent("#guide-hint")));
		await frame().click("#passkeyBtn");
		await frame().waitForURL((u) => u.pathname !== "/login", { timeout: 30000 });
	}
	check("guide moves to adding an app", await waitStep("app"), await shell.textContent("#guide-hint"));

	await shell.click("#guide-action");
	await frame().waitForURL(/\/install$/, { timeout: 30000 });
	await frame().waitForSelector("#subdomain", { timeout: 30000 });
	check("Add marki fills in marki and shows the preview", true);
	await frame().click("button:has-text(\"Install\")");
	const t = Date.now();
	check("guide notices the install", await waitStep("open", 180000), `${((Date.now() - t) / 1000).toFixed(1)}s, ${await shell.textContent("#guide-hint")}`);

	await shell.click("#guide-action");
	await frame().waitForURL(/\/s\/marki\/$/, { timeout: 30000 });
	await frame().waitForLoadState("load");
	check("Open marki shows marki in the frame", /Welcome to your wiki/.test(await frame().content()));
	check("guide finishes", await waitStep("done", 15000), await shell.textContent("#guide-hint"));

	await shell.click("#guide-close");
	await shell.reload();
	await shell.waitForFunction(() => window.basesDemo?.state === "ready", null, { timeout: 300000 });
	check("hidden guide stays hidden after reload", await shell.isHidden("#guide"));
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
