// SPDX-License-Identifier: MIT
// Headless Chromium for the browser tests (never anyone's own browser).
// playwright-core comes from demo/web/node_modules (npm ci in demo/web), else
// the sandbox copy in .tools/pw. The browser is $CHROME, else the sandbox's
// headless shell, else an installed Google Chrome (CI runners have one).
import { existsSync } from "node:fs";

const local = new URL("../../../.tools/bin/chrome-headless", import.meta.url).pathname;

async function playwright() {
	try { return await import("playwright-core"); } catch {
		return import(new URL("../../../.tools/pw/node_modules/playwright-core/index.mjs", import.meta.url).href);
	}
}

export async function launch() {
	const { chromium } = await playwright();
	const args = ["--no-sandbox"];
	if (process.env.CHROME) return chromium.launch({ executablePath: process.env.CHROME, args });
	if (existsSync(local)) return chromium.launch({ executablePath: local, args });
	return chromium.launch({ channel: "chrome", args });
}
