// Passkey registration + sign-in through the relay, in headless Chromium with
// a CDP virtual authenticator (Chromium only; real browsers are a manual check).
//   node demo/web/test/passkey.mjs
import { launch } from "./browser.mjs";
import { startServer } from "../server.mjs";

const results = [];
const check = (name, ok, detail = "") => { results.push({ name, ok }); console.log(`${ok ? "PASS" : "FAIL"}: ${name}${detail ? ` — ${detail}` : ""}`); };

const server = await startServer(0);
const origin = `http://localhost:${server.address().port}`;
const browser = await launch();
try {
	const ctx = await browser.newContext();
	// SIMULATE_FIREFOX=1: no Request.prototype.body (Firefox), to check the shell's polyfill.
	if (process.env.SIMULATE_FIREFOX === "1") await ctx.addInitScript(() => { delete Request.prototype.body; });
	const shell = await ctx.newPage();
	await shell.goto(`${origin}/shell/`);
	await shell.waitForFunction(() => ["ready", "failed"].includes(window.basesDemo?.state), null, { timeout: 300000 });
	if (await shell.evaluate(() => basesDemo.state) !== "ready") throw new Error(await shell.textContent("#log"));

	const tab = await ctx.newPage();
	tab.on("console", (m) => console.log(`  [tab console] ${m.type()}: ${m.text()}`));
	const cdp = await ctx.newCDPSession(tab);
	await cdp.send("WebAuthn.enable");
	const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", { options: {
		protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true,
		isUserVerified: true, automaticPresenceSimulation: true } });

	const inv = await shell.evaluate(() => basesDemo.exec("bases --config /etc/bases.yaml invite"));
	const inviteURL = inv.stdout.trim();
	check("invite link uses the demo origin", inviteURL.startsWith(`${origin}/register?token=`), inviteURL);

	await tab.goto(inviteURL);
	check("register page renders", /passkey/i.test(await tab.content()), await tab.title());
	if (await tab.$("#username")) { await tab.fill("#username", "demo"); await tab.fill("#email", "demo@example.com"); }
	await tab.click("#passkeyBtn");
	await tab.waitForURL((u) => !u.pathname.startsWith("/register"), { timeout: 60000 });
	const { credentials } = await cdp.send("WebAuthn.getCredentials", { authenticatorId });
	check("passkey created (RP ID = localhost)", credentials.length === 1 && credentials[0].rpId === "localhost", `rpId ${credentials[0]?.rpId}`);
	console.log(`  after register: ${tab.url()}`);

	tab.on("response", (r) => { if (!r.url().includes("/static/")) console.log(`  [resp] ${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}${new URL(r.url()).search.slice(0, 30)} -> ${r.headers()["location"] ?? ""}`); });
	// Sign in if we landed on the login page.
	if (new URL(tab.url()).pathname === "/login") {
		await tab.click("#passkeyBtn");
		await tab.waitForURL((u) => u.pathname !== "/login", { timeout:  15000 }).catch(async () => console.log("  jar:", await shell.evaluate(() => localStorage.getItem("bases-demo-cookies"))));
	}
	console.log(`  after login: ${tab.url()}`);
	const resp = await tab.goto(`${origin}/`);
	const path = new URL(tab.url()).pathname;
	check("signed in: dashboard loads, not the login page", resp.status() === 200 && path !== "/login" && !path.startsWith("/auth"), `${path} "${await tab.title()}"`);

	const jar = JSON.parse(await shell.evaluate(() => localStorage.getItem("bases-demo-cookies")) ?? "[]");
	check("session cookie kept by the relay jar", jar.length > 0, jar.map((c) => c.name).join(", "));
	const visible = await tab.evaluate(() => document.cookie);
	check("cookies not visible to page JS", visible === "", `document.cookie=${JSON.stringify(visible)}`);

	// Install a bundled app from the UI by name (no git clone: the guest is offline).
	await tab.goto(`${origin}/install`);
	await tab.fill("#source", "nope");
	await tab.click("button:has-text(\"Preview\")");
	await tab.waitForSelector("text=Bundled apps you can install by name", { timeout: 30000 });
	check("unknown name lists bundled apps", /marki/.test(await tab.textContent("#install-region")));
	await tab.fill("#source", "marki");
	await tab.click("button:has-text(\"Preview\")");
	await tab.waitForSelector("#subdomain", { state: "attached", timeout: 30000 });
	check("preview of bundled marki", (await tab.inputValue("#subdomain")) === "marki");
	check("demo hides the subdomain field, shows the address", !(await tab.$("label[for=subdomain]")) && /\/s\/marki/.test(await tab.textContent("#install-region")), (await tab.textContent(".preview-kv")).replace(/\s+/g, " ").trim());
	const tInstall = Date.now();
	await tab.click("button:has-text(\"Install\")");
	await tab.waitForFunction(() => /Done\.|is running|failed|error/i.test(document.body.innerText) || location.pathname === "/services", null, { timeout: 180000 });
	const progress = await tab.evaluate(() => document.body.innerText);
	check("install from the UI finishes", /Done\.|is running/.test(progress) || new URL(tab.url()).pathname === "/services", `${((Date.now() - tInstall) / 1000).toFixed(1)}s`);
	await tab.goto(`${origin}/services`);
	check("marki listed under services", /marki/.test(await tab.textContent("body")));
	const links = await tab.$$eval("a[href*=\"marki\"]", (as) => as.map((a) => a.getAttribute("href")));
	check("service links use the demo path, not a subdomain", links.length > 0 && links.every((h) => h === `${origin}/s/marki`), links.join(" "));
	await tab.goto(`${origin}/`);
	const cards = await tab.$$eval("a.service-card", (as) => as.map((a) => a.getAttribute("href")));
	check("dashboard card links to the demo path", cards.includes(`${origin}/s/marki`), cards.join(" "));
	const viaCard = await tab.goto(cards[0]);
	check("following the card opens marki", viaCard.status() === 200 && /Welcome to your wiki/.test(await tab.content()), tab.url());
	const svc = await tab.goto(`${origin}/s/marki/`);
	check("marki served at /s/marki/", svc.status() === 200 && /Welcome to your wiki/.test(await tab.content()));
} finally {
	await browser.close();
	server.close();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
