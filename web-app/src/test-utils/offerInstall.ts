/** Dispatches the Chromium install event, which jsdom never fires. Wrap in act() when a component is mounted. */
export function offerInstall() {
  const prompt = jest.fn().mockResolvedValue(undefined);
  const event = Object.assign(new Event("beforeinstallprompt", { cancelable: true }), {
    prompt,
    userChoice: Promise.resolve({ outcome: "accepted" as const }),
  });
  window.dispatchEvent(event);
  return { event, prompt };
}
