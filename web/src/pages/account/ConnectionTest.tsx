import type { ConnectionTest as Result } from "../../api/connectors.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, type IconName } from "../../ui/index.ts";
import { useAreaText } from "../oauth/ConnectorGrant.tsx";

const icons: Record<string, IconName> = { ok: "check", failed: "alert", off: "lock" };

/** The outcome of "Test": whether the sign-in works, the repositories reached and each area read. */
export function ConnectionTestResult({ result }: { result: Result }) {
  const t = useT("connectors");
  const area = useAreaText();
  const label = (id: string) => (id === "signin" || id === "repositories" || id === "git" ? t(`test.${id}`) : area(id));
  const detail = (c: Result["checks"][number]) => {
    if (c.id === "signin") return t(`test.signin.${c.detail ?? "ok"}`);
    if (c.id === "repositories" && c.state === "ok") return t("test.repositories.count", { count: c.detail ?? "0" });
    if (c.state === "off") return t("test.off");
    if (c.detail) return c.detail;
    if (c.id === "git") return t("test.git.ok");
    return t(c.level === "write" ? "test.write" : "test.ok");
  };
  return (
    <div className="cn-test" role="status">
      <b>{t(result.ok ? "test.good" : "test.bad")}</b>
      {result.tools > 0 && <p className="ui-note">{t("test.tools", { count: result.tools })}</p>}
      <ul>
        {result.checks.map((c) => (
          <li key={c.id} className={`cn-test-${c.state}`}>
            <Icon name={icons[c.state] ?? "info"} />
            <span>{label(c.id)}</span>
            <span>{detail(c)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}
