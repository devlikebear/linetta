/** Saves whatever a screen still holds; false when it could not. */
type Save = () => Promise<boolean>;

const saves = new Set<Save>();

/** Registers what must be saved before the app restarts into an update.
 *  Returns the unregister function. */
export function onBeforeRestart(save: Save): () => void {
  saves.add(save);
  return () => {
    saves.delete(save);
  };
}

/** Whether everything on screen is saved, so ending the process loses nothing. */
export async function saveBeforeRestart(): Promise<boolean> {
  // Fields that save when they lose focus. Pressing the restart button does
  // not move focus in WebKit.
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  const results = await Promise.all([...saves].map((save) => save().catch(() => false)));
  return results.every(Boolean);
}
