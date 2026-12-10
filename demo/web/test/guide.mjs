// The getting-started guide, driven like a new visitor: only the shell's
// buttons, the sign-in popup and the bases frame (create account -> passkey
// -> add marki -> open it; later: signed out -> Sign in). WebAuthn is made
// to fail inside frames, as Bitwarden's extension does, so the passkey steps
// must run top-level. Headless Chromium, CDP virtual authenticators.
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
	await ctx.addInitScript(() => {
		if (window === window.top) return;
		const no = () => Promise.reject(new DOMException("Invalid 'sameOriginWithAncestors' value", "NotAllowedError"));
		navigator.credentials.create = no;
		navigator.credentials.get = no;
	});
	// Every popup gets a virtual authenticator holding the passkeys made so far.
	let passkeys = [];
	ctx.on("page", async (p) => {
		const cdp = await ctx.newCDPSession(p);
		await cdp.send("WebAuthn.enable");
		const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", { options: {
			protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true,
			isUserVerified: true, automaticPresenceSimulation: true } });
		for (const credential of passkeys) await cdp.send("WebAuthn.addCredential", { authenticatorId, credential });
		const t = setInterval(() => cdp.send("WebAuthn.getCredentials", { authenticatorId })
			.then((r) => { if (r.credentials.length) passkeys = r.credentials; }, () => clearInterval(t)), 200);
		p.on("close", () => clearInterval(t));
	});

	const shell = await ctx.newPage();
	shell.on("console", (m) => { if (/error|fail/i.test(m.text())) console.log(`  [shell console] ${m.text()}`); });
	await shell.goto(`${origin}/shell/`);
	await shell.waitForFunction(() => ["ready", "failed"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	if (await shell.evaluate(() => basesDemo.state) !== "ready") throw new Error(await shell.textContent("#log"));

	const waitStep = (s, ms = 60000) => shell.waitForFunction((s) => basesDemo.guide?.step === s, s, { timeout: ms }).then(() => true, () => false);
	const frame = () => shell.frames().find((f) => f.parentFrame() === shell.mainFrame());

	check("guide starts at the account step", await waitStep("account"), await shell.textContent("#guide-hint"));
	check("button reads Create first account", (await shell.textContent("#guide-action")) === "Create first account");
	const [popup] = await Promise.all([ctx.waitForEvent("page"), shell.click("#guide-action")]);
	await popup.waitForURL(/\/register\?token=/, { timeout: 30000 });
	await popup.waitForSelector("#passkeyBtn");
	check("sign-up opens top-level in a popup", true, new URL(popup.url()).pathname);
	if (await popup.$("#username")) { await popup.fill("#username", "demo"); await popup.fill("#email", "demo@example.com"); }
	await popup.click("#passkeyBtn");
	await popup.waitForURL((u) => !u.pathname.startsWith("/register"), { timeout: 60000 });
	if (!popup.isClosed() && new URL(popup.url()).pathname === "/login") {
		console.log("  signing in inside the popup");
		await popup.click("#passkeyBtn");
	}
	await popup.waitForEvent("close", { timeout: 30000 }).catch(() => {});
	check("popup closes once signed in", popup.isClosed());
	check("guide moves to adding an app", await waitStep("app"), await shell.textContent("#guide-hint"));
	check("frame is signed in", !/^\/(login|register)/.test(new URL(frame().url()).pathname), frame().url());

	const hint = () => shell.textContent("#guide-hint");
	const waitHint = (re) => shell.waitForFunction((src) => new RegExp(src).test(document.getElementById("guide-hint").textContent), re.source, { timeout: 15000 }).then(() => true, () => false);
	check("step 2 explains Install service and marki", /Install service/.test(await hint()) && /marki/.test(await hint()), await hint());
	check("step 2 offers Do it for me", (await shell.textContent("#guide-action")) === "Do it for me");
	if (process.env.SHOTS) await shell.screenshot({ path: `${process.env.SHOTS}/guide-step2.png` });
	// Follow the written instructions, as a visitor would.
	await frame().click("text=Install service");
	await frame().waitForURL(/\/install$/, { timeout: 30000 });
	check("install page: hint says type marki and Preview", await waitHint(/Type marki.*Preview/), await hint());
	await frame().fill("#source", "marki");
	await frame().click("button:has-text(\"Preview\")");
	await frame().waitForSelector("#subdomain", { state: "attached", timeout: 30000 });
	check("preview: hint says press Install", await waitHint(/Press Install/), await hint());
	await frame().click("button:has-text(\"Install\")");
	const t = Date.now();
	check("guide notices the install", await waitStep("open", 180000), `${((Date.now() - t) / 1000).toFixed(1)}s, ${await shell.textContent("#guide-hint")}`);

	await shell.click("#guide-action");
	await frame().waitForURL(/\/s\/marki\/$/, { timeout: 30000 });
	await frame().waitForLoadState("load");
	check("Open marki shows marki in the frame", /Welcome to your wiki/.test(await frame().content()));
	check("guide finishes", await waitStep("done", 15000), await shell.textContent("#guide-hint"));

	// Hide the guide, sign out (drop the jar), reload: the header offers Sign in.
	await shell.click("#guide-close");
	await shell.evaluate(() => localStorage.removeItem("bases-demo-cookies"));
	await shell.reload();
	await shell.waitForFunction(() => window.basesDemo?.state === "ready", null, { timeout: 300000 });
	check("hidden guide stays hidden after reload", await shell.isHidden("#guide"));
	await shell.waitForSelector("#signin", { state: "visible", timeout: 30000 }).catch(() => {});
	check("signed out: header offers Sign in", await shell.isVisible("#signin"), frame().url());
	const [popup2] = await Promise.all([ctx.waitForEvent("page"), shell.click("#signin")]);
	await popup2.waitForSelector("#passkeyBtn", { timeout: 30000 });
	await popup2.click("#passkeyBtn");
	await popup2.waitForEvent("close", { timeout: 30000 }).catch(() => {});
	await frame().waitForURL((u) => !/^\/(login|register)/.test(u.pathname), { timeout: 15000 }).catch(() => {});
	check("sign-in popup signs the frame in", popup2.isClosed() && !/^\/(login|register)/.test(new URL(frame().url()).pathname), frame().url());
	check("Sign in button hides again", await shell.isHidden("#signin"));
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
