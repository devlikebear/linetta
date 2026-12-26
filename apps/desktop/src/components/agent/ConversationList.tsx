import { useState } from "react";
import { Trash2 } from "lucide-react";
import type { AgentConversation } from "../../lib/types";
import { useI18n } from "../../lib/i18n";

/** When a conversation was last used. The year only when it is not this one. */
function lastUsed(at: number, language: string): string {
  const date = new Date(at);
  return new Intl.DateTimeFormat(language, {
    year: date.getFullYear() === new Date().getFullYear() ? undefined : "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(date);
}

/** The work's conversations with the agent, under the panel's header. `null`
 *  while they load. `disabled` while a turn runs: the engine will not leave or
 *  delete a conversation a turn is writing to. */
export function ConversationList({
  conversations,
  disabled,
  onOpen,
  onDelete,
}: {
  conversations: AgentConversation[] | null;
  disabled: boolean;
  onOpen: (conversation: AgentConversation) => void;
  onDelete: (conversation: AgentConversation) => void;
}) {
  const { t, language } = useI18n();
  const [confirming, setConfirming] = useState<string | null>(null);
  if (conversations === null) return null;
  if (conversations.length === 0) {
    return <p className="agent-conversations agent-empty" data-testid="agent-conversations">{t("agentPanel.conversations.empty")}</p>;
  }
  return (
    <ul className="agent-conversations" data-testid="agent-conversations" aria-label={t("agentPanel.conversations")}>
      {conversations.map((c) => {
        const title = c.title || t("agentPanel.conversations.untitled");
        if (confirming === c.id) {
          return (
            <li key={c.id} className="is-confirming" role="alertdialog" aria-label={t("agentPanel.conversations.delete")}>
              <p><strong>{title}</strong>{t("agentPanel.conversations.deleteConfirm")}</p>
              <div className="agent-fresh-actions">
                <button type="button" className="btn ghost sm" onClick={() => setConfirming(null)}>{t("common.cancel")}</button>
                <button
                  type="button"
                  className="btn accent sm"
                  data-testid="agent-conversation-delete-go"
                  disabled={disabled}
                  onClick={() => {
                    setConfirming(null);
                    onDelete(c);
                  }}
                >
                  {t("common.delete")}
                </button>
              </div>
            </li>
          );
        }
        return (
          <li key={c.id} className={c.open ? "is-open" : undefined}>
            <button
              type="button"
              className="agent-conversation"
              data-testid="agent-conversation"
              aria-current={c.open ? "true" : undefined}
              disabled={disabled}
              onClick={() => onOpen(c)}
            >
              <span className="agent-conversation-title">{title}</span>
              <span className="agent-conversation-when">
                {c.open ? `${t("agentPanel.conversations.open")} · ` : ""}{lastUsed(c.updated_at, language)}
              </span>
              {c.excerpt ? <span className="agent-conversation-excerpt">{c.excerpt}</span> : null}
            </button>
            <button
              type="button"
              className="panel-close"
              data-testid="agent-conversation-delete"
              aria-label={`${t("agentPanel.conversations.delete")}: ${title}`}
              title={t("agentPanel.conversations.delete")}
              disabled={disabled}
              onClick={() => setConfirming(c.id)}
            >
              <Trash2 size={14} />
            </button>
          </li>
        );
      })}
    </ul>
  );
}
