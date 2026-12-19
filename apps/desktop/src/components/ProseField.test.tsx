import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { ProseField } from "./ProseField";

vi.mock("../lib/rpc", () => ({ settings: { get: () => Promise.resolve({ language: "ko" }) } }));

function Field({ initial, onCommit }: { initial: string; onCommit?: () => void }) {
  const [value, setValue] = useState(initial);
  return (
    <I18nProvider>
      <ProseField title="계획" value={value} placeholder="적어 두세요" onChange={setValue} onCommit={onCommit} />
    </I18nProvider>
  );
}

describe("ProseField", () => {
  it("reads as formatted text and edits the text as it was written", () => {
    const source = "[개편] 서린이 이긴다.\n- 첫째\n- 둘째";
    const onCommit = vi.fn();
    render(<Field initial={source} onCommit={onCommit} />);
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.getAllByRole("listitem")).toHaveLength(2);
    expect(screen.getByText("[개편]").tagName).toBe("STRONG");

    fireEvent.click(screen.getByRole("button", { name: "계획 편집" }));
    const box = screen.getByRole("textbox", { name: "계획" });
    expect(box).toHaveFocus();
    expect(box).toHaveValue(source);

    fireEvent.blur(box);
    expect(onCommit).toHaveBeenCalledOnce();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("shows an empty field as a box and keeps it open while the first words are typed", () => {
    render(<Field initial="" />);
    const box = screen.getByRole("textbox", { name: "계획" });
    fireEvent.focus(box);
    fireEvent.change(box, { target: { value: "첫" } });
    expect(screen.getByRole("textbox", { name: "계획" })).toBe(box);
  });

  it("folds a long text until asked", () => {
    const { container } = render(<Field initial={"서린은 손목을 짚는다. ".repeat(60)} />);
    expect(container.querySelector(".is-folded")).not.toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    expect(container.querySelector(".is-folded")).toBeNull();
    expect(screen.getByRole("button", { name: "접기" })).toBeInTheDocument();
  });
});
