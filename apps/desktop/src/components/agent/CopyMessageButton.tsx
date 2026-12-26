import { useEffect, useRef, useState } from "react";
import { Check, Copy } from "lucide-react";
import { useI18n } from "../../lib/i18n";

/** How long the button says what came of a copy before it offers one again. */
const RESULT_MS = 2000;

/** Copies one message of the conversation. A reply goes out as the markdown
 *  the agent wrote, not as the text on screen, so its headings and lists
 *  survive the trip to another agent or a document. */
export function CopyMessageButton({ text }: Readonly<{ text: string }>) {
  const { t } = useI18n();
  const [result, setResult] = useState<"copied" | "failed" | null>(null);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  const copy = async () => {
    let next: "copied" | "failed" = "copied";
    try {
      if (!navigator.clipboard?.writeText) throw new Error("clipboard unavailable");
      await navigator.clipboard.writeText(text);
    } catch {
      next = "failed";
    }
    setResult(next);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setResult(null), RESULT_MS);
  };

  return (
    <button
      type="button"
      className={`msg-copy${result ? ` is-${result}` : ""}`}
      data-testid="agent-copy"
      aria-label={t("agentPanel.copy")}
      title={t("agentPanel.copy")}
      onClick={() => void copy()}
    >
      {result === "copied" ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
      <span role="status">{result ? t(`agentPanel.copy.${result}`) : ""}</span>
    </button>
  );
}
