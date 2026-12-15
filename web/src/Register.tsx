import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router";
import { createApiClient, toResult } from "@area/api-client";
import { useTranslation } from "@area/i18n";
import Field from "./Field";
import type { FieldMessage } from "./formErrors";
import { useSubmit } from "./useSubmit";

/**
 * Creating an account: the address and password. The code sent to that address
 * is entered on its own page, `/confirm`, which only receives the address.
 */
export default function Register({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const { problem, pending, submit } = useSubmit();

  const client = createApiClient(apiBaseUrl);
  const message = (key?: FieldMessage) => (key ? t(key) : undefined);

  async function register(event: FormEvent) {
    event.preventDefault();
    const sent = await submit(() =>
      toResult(client.POST("/accounts", { body: { email, password } }), {
        expectsBody: false,
      }),
    );
    // The password stays here: it must not reach the URL or the history.
    if (sent) navigate("/confirm", { state: { email } });
  }

  const form = problem?.form;
  return (
    <section className="narrow" aria-labelledby="register-title">
      <h2 id="register-title">{t("register.title")}</h2>
      <form onSubmit={register} aria-busy={pending}>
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
          label={t("register.password")}
          hint={t("register.passwordHint")}
          type="password"
          name="password"
          autoComplete="new-password"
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
          {pending ? t("register.submitting") : t("register.submit")}
        </button>
      </form>
      <p>
        <Link to="/confirm">{t("register.haveCode")}</Link>
      </p>
    </section>
  );
}
