import { useEffect, useRef, useState } from "react";
import { Minus, Plus } from "lucide-react";
import { useI18n } from "../lib/i18n";
import type { PalettePreference, Settings, SettingsPatch, ThemePreference } from "../lib/types";
import "./ViewPopover.css";

interface Props {
  settings: Settings | null;
  onApply: (patch: SettingsPatch) => void;
  typewriter: boolean;
  onToggleTypewriter: () => void;
  focus: boolean;
  onToggleFocus: () => void;
}

const FONT_SIZE = { min: 15, max: 22, step: 1, initial: 20 };
const LINE_HEIGHT = { min: 1.6, max: 2.2, step: 0.1, initial: 1.92 };

const clamp = (value: number, { min, max }: { min: number; max: number }) => Math.min(max, Math.max(min, value));

/** How the manuscript looks: letters, paper and light, set where it is read. */
export function ViewPopover({ settings, onApply, typewriter, onToggleTypewriter, focus, onToggleFocus }: Readonly<Props>) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    window.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const size = settings?.editor_font_size || FONT_SIZE.initial;
  const leading = settings?.editor_line_height || LINE_HEIGHT.initial;
  const papers: Array<[PalettePreference, string]> = [
    ["hanji", t("settings.editor.paletteHanji")],
    ["paper", t("settings.editor.palettePaper")],
    ["bone", t("settings.editor.paletteBone")],
    ["press", t("settings.editor.palettePress")],
  ];
  const themes: Array<[ThemePreference, string]> = [
    ["light", t("settings.editor.themeLight")],
    ["dark", t("settings.editor.themeDark")],
    ["system", t("settings.editor.themeSystem")],
  ];

  const stepper = (label: string, value: string, onStep: (direction: -1 | 1) => void) => (
    <div className="view-row">
      <span>{label}</span>
      <span className="view-step" role="group" aria-label={label}>
        <button type="button" aria-label={t("workspace.view.less", { name: label })} onClick={() => onStep(-1)}><Minus size={15} /></button>
        <output>{value}</output>
        <button type="button" aria-label={t("workspace.view.more", { name: label })} onClick={() => onStep(1)}><Plus size={15} /></button>
      </span>
    </div>
  );
  const toggle = (label: string, on: boolean, onToggle: () => void) => (
    <button type="button" className="view-row" role="switch" aria-checked={on} onClick={onToggle}>
      <span>{label}</span>
      <span className={`switch${on ? " on" : ""}`} />
    </button>
  );

  return (
    <div className="view-popover-root" ref={rootRef}>
      <button
        type="button"
        className={`ws-tool icon-only view-glyph${open ? " is-active" : ""}`}
        title={t("workspace.view")}
        aria-label={t("workspace.view")}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        data-testid="ws-tool-view"
      >
        {t("workspace.view.glyph")}
      </button>
      {open && (
        <div className="view-popover" role="dialog" aria-label={t("workspace.view")}>
          {stepper(t("settings.editor.fontSize"), String(size), (d) =>
            onApply({ editor_font_size: clamp(size + d * FONT_SIZE.step, FONT_SIZE) }))}
          {stepper(t("settings.editor.lineHeight"), leading.toFixed(1), (d) =>
            // On the tenths, wherever the value started.
            onApply({ editor_line_height: clamp(Math.round((leading + d * LINE_HEIGHT.step) * 10) / 10, LINE_HEIGHT) }))}
          <div className="view-row">
            <span>{t("settings.editor.palette")}</span>
            <span className="view-papers" role="radiogroup" aria-label={t("settings.editor.palette")}>
              {papers.map(([id, name]) => (
                <button
                  key={id}
                  type="button"
                  role="radio"
                  aria-checked={(settings?.palette || "hanji") === id}
                  aria-label={name}
                  title={name}
                  data-palette={id}
                  onClick={() => onApply({ palette: id })}
                />
              ))}
            </span>
          </div>
          <div className="view-themes" role="group" aria-label={t("settings.editor.theme")}>
            {themes.map(([id, name]) => (
              <button
                key={id}
                type="button"
                aria-pressed={(settings?.theme || "system") === id}
                onClick={() => onApply({ theme: id })}
              >
                {name}
              </button>
            ))}
          </div>
          <div className="view-rule" />
          {toggle(t("workspace.typewriterMode"), typewriter, onToggleTypewriter)}
          {toggle(t("workspace.view.focus"), focus, onToggleFocus)}
        </div>
      )}
    </div>
  );
}
