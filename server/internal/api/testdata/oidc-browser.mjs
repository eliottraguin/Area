// Run through TestOIDCBrowser. No test route or credential is shipped in the SPA.
import assert from "node:assert/strict";
import { chromium } from "@playwright/test";

const base = process.argv[2];
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);

  async function signIn(subject) {
    await page.goto(base + "/finish");
    await page.evaluate(() => {
      document.querySelector("button").onclick = async () => {
        const encode = bytes => btoa(String.fromCharCode(...new Uint8Array(bytes)))
          .replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
        const verifier = encode(crypto.getRandomValues(new Uint8Array(32)));
        const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
        sessionStorage.setItem("verifier", verifier);
        const response = await fetch("/oidc/google/start", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ client: "web", code_challenge: encode(digest) }),
        });
        location.assign((await response.json()).authorization_url);
      };
    });
    await page.getByRole("button").click();
    await page.getByRole("link", { name: subject }).click();
    if (subject === "invalid") {
      assert.equal(await page.evaluate(() => JSON.parse(document.body.innerText).status), 400);
      return;
    }
    await page.waitForURL("**/finish?code=*");
    return page.evaluate(async () => {
      const code = new URL(location.href).searchParams.get("code");
      history.replaceState(null, "", "/finish");
      const code_verifier = sessionStorage.getItem("verifier");
      sessionStorage.removeItem("verifier");
      const result = await fetch("/oidc/exchange", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code, code_verifier }),
      });
      const { status, session, proof } = await result.json();
      window.decision = { proof, code_verifier };
      window.token = session?.token;
      return status;
    });
  }

  async function accountAndLogout() {
    return page.evaluate(async () => {
      const headers = { Authorization: "Bearer " + window.token };
      const account = await (await fetch("/account", { headers })).json();
      const logout = await fetch("/sessions/current", { method: "DELETE", headers });
      const after = await fetch("/account", { headers });
      if (!account.id || logout.status !== 204 || after.status !== 401) throw Error("Session check failed");
      return account.id;
    });
  }

  assert.equal(await signIn("alice"), "account_choice_required");
  await page.evaluate(async () => {
    const response = await fetch("/oidc/register", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(window.decision),
    });
    if (response.status !== 201) throw Error("Registration failed");
    window.token = (await response.json()).token;
  });
  const first = await accountAndLogout();
  assert.equal(await signIn("alice"), "authenticated");
  assert.equal(await accountAndLogout(), first);
  await signIn("invalid");

  assert.equal(await signIn("bob"), "account_choice_required");
  await page.evaluate(async () => {
    const headers = { "Content-Type": "application/json" };
    const local = await fetch("/sessions", {
      method: "POST", headers,
      body: JSON.stringify({ email: "person@yahoo.test", password: "example-passphrase" }),
    });
    window.token = (await local.json()).token;
    const link = await fetch("/account/identities", {
      method: "POST",
      headers: { ...headers, Authorization: "Bearer " + window.token },
      body: JSON.stringify(window.decision),
    });
    if (link.status !== 204) throw Error("Link failed");
  });
  const yahoo = await accountAndLogout();
  assert.notEqual(first, yahoo);
  assert.equal(await signIn("bob"), "authenticated");
  assert.equal(await accountAndLogout(), yahoo);
} finally {
  await browser.close();
}
