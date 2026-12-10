# bases in a browser tab (demo, Phase 0)

The real bases binary (arm64) runs inside unkernel (Linux compiled to
WebAssembly) in your tab. A Service Worker relays this origin's requests to
the guest: bases' UI at `/`, services at `/s/<name>/`.

## Run it

```sh
source env.sh
demo/fetch.sh                    # pinned downloads (demo/vendor.lock) -> vendor/, builds marki
demo/build-payload.sh            # bases + apps + container rootfs -> .cache/demo/img (chunks)
demo/build-site.sh               # the static site, as deployed -> .cache/site
SITE=.cache/site node demo/web/server.mjs 8000   # serve it on http://localhost:8000
```

CI (`.github/workflows/pages.yml`) runs the same steps plus every test
below, and deploys `main` to GitHub Pages.

Open **http://localhost:8000/shell/** (use `localhost`, not `127.0.0.1`:
passkeys need a hostname). Needs JSPI: Chrome/Edge 137+, Firefox 153+,
Safari 27+.

## Automated checks (headless Chromium only, never your browser)

```sh
node --test demo/web/test/*.test.mjs   # cookie jar, split payload
export SITE=.cache/site          # test the built site (else the tree, see server.mjs)
node demo/web/test/e2e.mjs       # boot, bases UI, install marki, iframe + second tab, asleep page
node demo/web/test/passkey.mjs   # invite, passkey registration, sign-in, install from the UI
node demo/web/test/persist.mjs   # reload keeps state, follower tab, reset
NO_COI=1 node demo/web/test/e2e.mjs   # host without COOP/COEP headers
spikes/run-guest.sh spikes/guest/spike1-e2e.sh   # same flow in Node, no browser
```

## Manual checks for real browsers

For each of Chrome, Firefox and Safari:

1. Open the shell; it should reach "Your server is running." in a few
   seconds and show the bases sign-in page in the frame.
2. Create an invite: there is no UI for the first one yet. In the shell
   tab's devtools console run
   `(await basesDemo.exec("bases --config /etc/bases.yaml invite")).stdout`
   and open the printed link.
3. Register with a real passkey (platform authenticator and, if you have
   one, a security key); you should land signed in on the dashboard.
4. Install marki: `await basesDemo.exec("echo | bases --config /etc/bases.yaml install /srv/basefiles/marki")`,
   then open `/s/marki/` in the frame and in a second tab.
5. Close the shell tab and reload the second tab: "Your server is asleep".

Note what breaks and in which browser.

## Known limits (Phase 0)

- State is kept in this browser (IndexedDB, per origin): a reload keeps
  users, sessions and services (running ones are started again). One tab
  runs the server; other shell tabs show it. "Reset server" wipes it.
  The last second or so of writes before closing the tab can be lost.
- The server (or host) must stay reachable: disks are read lazily over HTTP.
- Services that do OIDC discovery against the public URL (the SSO second
  act) do not work yet: needs the guest-side hosts/TLS trick.
- No onboarding UI yet. Bundled apps install from the bases UI by name
  (`marki`); the first invite still comes from the console.
- The payload (about 100 MiB) is published as 32 MiB chunk files plus
  `img/payload.json` (GitHub Pages caps files at 100 MB); the shell
  reassembles the byte ranges the VM asks for, and first boot fetches only
  what it reads. The image is reproducible, so an unchanged payload keeps
  its chunk URLs across deploys.

## Hosting (GitHub Pages behind Cloudflare)

The site is static; it needs the domain's root (paths are absolute) and,
for best results, two response headers that GitHub Pages cannot send:

    Cross-Origin-Opener-Policy: same-origin
    Cross-Origin-Embedder-Policy: require-corp

Cloudflare (proxied DNS record) adds them with a Response Header Transform
Rule. Without them the demo still works: the Service Worker adds them to the
shell page and the shell reloads once on the first visit.

GitHub: Settings -> Pages -> Source "GitHub Actions", custom domain set
there (an Actions deploy ignores CNAME files), "Enforce HTTPS" once the
certificate is issued.
