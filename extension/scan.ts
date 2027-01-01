// Reads the TOTP QR codes of what a person sees in a tab. The picture and what
// is read stay in the page of the extension that asked: nothing of them is sent,
// stored, or logged, and no message from elsewhere takes a picture.

// Which Chrome has on some systems alone, and chrome-types does not say.
declare class BarcodeDetector {
  static getSupportedFormats(): Promise<string[]>;
  constructor(options: { formats: string[] });
  detect(picture: HTMLImageElement): Promise<{ rawValue: string }[]>;
}

export async function reads(): Promise<boolean> {
  if (!("BarcodeDetector" in globalThis)) return false;
  return (await BarcodeDetector.getSupportedFormats().catch((): string[] => [])).includes(
    "qr_code",
  );
}

// The otpauth://totp/ URIs in view in the active tab of a window, each once. The
// click that opened acred on the tab lets it take the picture.
export async function codes(windowId: number): Promise<string[]> {
  const picture = new Image();
  picture.src = await chrome.tabs.captureVisibleTab(windowId, { format: "png" });
  await picture.decode();
  const found = await new BarcodeDetector({ formats: ["qr_code"] }).detect(picture);
  const uris = found.map((code) => code.rawValue);
  return [...new Set(uris.filter((uri) => uri.startsWith("otpauth://totp/")))];
}
