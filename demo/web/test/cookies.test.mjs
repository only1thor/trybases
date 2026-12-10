// node --test demo/web/test/cookies.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { CookieJar } from "../shell/cookies.js";

const mem = () => { const m = new Map(); return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v) }; };

test("stores, scopes by path, expires and replaces", () => {
	const jar = new CookieJar(mem(), "k");
	const now = Date.parse("2026-12-10T00:00:00Z");
	jar.store(["session=abc; Path=/; HttpOnly", "sid=1; Path=/s/wiki", "old=x; Max-Age=0", "pref=2"], "/s/wiki/page", now);
	assert.equal(jar.header("/", now), "session=abc");
	assert.match(jar.header("/s/wiki/x", now), /sid=1/);
	assert.match(jar.header("/s/wiki/x", now), /pref=2/);
	assert.doesNotMatch(jar.header("/s/wikiX", now), /sid=1/);
	jar.store(["session=def; Path=/; Expires=Wed, 02 Jan 2030 03:04:05 GMT"], "/", now);
	assert.equal(jar.header("/", now), "session=def");
	assert.equal(jar.header("/", Date.parse("2031-01-01")), "");
});

test("persists in storage", () => {
	const s = mem();
	new CookieJar(s, "k").store(["a=1; Path=/"], "/");
	assert.equal(new CookieJar(s, "k").header("/"), "a=1");
});
