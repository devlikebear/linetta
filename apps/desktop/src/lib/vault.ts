import { localeForLanguage } from "./i18n";
import { vaultApi } from "./rpc";
import type { AppLanguage, VaultItemView, VaultOverview, VaultWorkState } from "./types";

export function formatVaultBytes(bytes: number): string {
  if (bytes < 1 << 20) return `${(bytes / (1 << 10)).toFixed(0)} KiB`;
  return `${(bytes / (1 << 20)).toFixed(1)} MiB`;
}

/** PocketBase writes a space where ISO has a T, which not every parser takes. */
export function formatVaultDate(value: string, language: AppLanguage): string {
  const date = new Date(value.replace(" ", "T"));
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleDateString(localeForLanguage(language));
}

let imagesOmitted: Promise<boolean> | null = null;

/** Whether the writer left pictures out of what travels. Asked only for a
 *  picture that failed to load, and remembered: the answer takes adding up the
 *  library. A build with no vault has left nothing out. */
export function vaultImagesOmitted(): Promise<boolean> {
  imagesOmitted ??= vaultApi
    .items()
    .then(({ categories }) => categories.some((c) => c.id === "images" && !c.enabled))
    .catch(() => false);
  return imagesOmitted;
}

export function forgetImagesOmitted(): void {
  imagesOmitted = null;
}

/** Whether this device can act on a work at all: anything less goes through the
 *  settings pane, which owns every step of getting there. */
export function vaultReady(overview: VaultOverview): boolean {
  const mode = overview.account?.mode;
  return overview.connected && overview.key_stored && !overview.key_mismatch && mode !== undefined && mode !== "none";
}

/** Works on this device with a newer version on the server. Only ever shown:
 *  pulling replaces the manuscript, so it waits for the writer. The engine names
 *  the work of every item its key opens, so a project id alone does not mean the
 *  work is here: an item only on another device has no base and would always
 *  look newer, and its link would open a work this library does not have. */
export function vaultNewVersions(overview: VaultOverview): VaultItemView[] {
  return overview.items.filter(
    (item) => item.on_this_device && !item.deleted && item.head_revision > item.base_revision,
  );
}

/** The two states that mean the server has something this device does not. */
export function vaultNeedsAttention(state: VaultWorkState | null): boolean {
  return state === "remote_changes" || state === "conflict";
}
