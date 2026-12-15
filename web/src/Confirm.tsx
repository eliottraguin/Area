import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useLocation } from "react-router";
import { createApiClient, toResult } from "@area/api-client";
import { useTranslation } from "@area/i18n";
import Field from "./Field";
import type { FieldMessage } from "./formErrors";
import { useSubmit } from "./useSubmit";

/** The address registration sends along; nothing else is kept in the history. */
function addressFrom(state: unknown) {
  const email = (state as { email?: unknown } | null)?.email;
  return typeof email === "string" ? email : undefined;
}

/**
 * Confirms an account with the code received by email. It is a page of its own,
 * so a user who left registration can come back to it with their code.
 */
export default function Confirm({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation();
  const sentTo = addressFrom(useLocation().state);
  const [email, setEmail] = useState(sentTo ?? "");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [done, setDone] = useState(false);
  const { problem, pending, submit } = useSubmit();

  // The result replaces the form: put the reader at its title.
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (done) title.current?.focus();
  }, [done]);

  const client = createApiClient(apiBaseUrl);
  const message = (key?: FieldMessage) => (key ? t(key) : undefined);

  async function confirm(event: FormEvent) {
    event.preventDefault();
    const confirmed = await submit(() =>
      toResult(
        client.POST("/accounts/confirm", { body: { email, code, password } }),
        {
          expectsBody: false,
        },
      ),
    );
    if (confirmed) {
      setPassword("");
      setCode("");
      setDone(true);
    }
  }

  if (done) {
    return (
      <section className="narrow" aria-labelledby="confirm-title">
        <h2 id="confirm-title" ref={title} tabIndex={-1}>
          {t("confirm.title")}
        </h2>
        <p role="status">{t("confirm.done")}</p>
        <p>
          <Link to="/login">{t("confirm.signIn")}</Link>
        </p>
      </section>
    );
  }

  const form = problem?.form;
  return (
    <section className="narrow" aria-labelledby="confirm-title">
      <h2 id="confirm-title">{t("confirm.title")}</h2>
      <p>
        {sentTo
          ? t("confirm.intro", { email: sentTo })
          : t("confirm.introNoEmail")}
      </p>
      <form onSubmit={confirm} aria-busy={pending}>
        <Field
          label={t("register.email")}
          type="email"
          name="email"
          autoComplete="email"
          required
          maxLength={254}
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={message(problem?.fields.email)}
        />
        <Field
          label={t("confirm.code")}
          type="text"
          name="code"
          inputMode="numeric"
          autoComplete="one-time-code"
          required
          pattern="[0-9]{6}"
          maxLength={6}
          value={code}
          onChange={(event) => setCode(event.target.value.trim())}
          error={message(problem?.fields.code)}
        />
        <Field
          label={t("register.password")}
          hint={t("register.passwordHint")}
          type="password"
          name="password"
          autoComplete="current-password"
          required
          minLength={8}
          maxLength={128}
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={message(problem?.fields.password)}
        />
        {form && (
          <p role="alert">
            {form.key === "errors.http"
              ? t(form.key, form.values)
              : t(form.key)}
          </p>
        )}
        <button type="submit" disabled={pending}>
          {pending ? t("confirm.submitting") : t("confirm.submit")}
        </button>
      </form>
      <p>
        <Link to="/register">{t("confirm.back")}</Link>
      </p>
    </section>
  );
}
