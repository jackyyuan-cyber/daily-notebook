// PDF text for search, read with pdf.js (loaded only when a PDF arrives).
// Display uses the WebView's own PDF viewer; this only extracts text.

export const isPdf = (f: File) => f.type === "application/pdf" || /\.pdf$/i.test(f.name);

const MAX_TEXT = 50_000;

/**
 * PDFs that macOS writes often name CJK radicals (U+2E80–U+2FDF) in place of
 * the ideographs they look like ("第⼀章" for "第一章"); NFKC maps them back,
 * so searching for what one sees finds it.
 */
export const fixRadicals = (s: string) => s.replace(/[⺀-⿟]/g, (c) => c.normalize("NFKC"));

export async function readPdf(file: Blob): Promise<{ pages: number; text: string }> {
  const [pdfjs, { default: workerUrl }] = await Promise.all([
    import("pdfjs-dist"),
    import("pdfjs-dist/build/pdf.worker.min.mjs?url"),
  ]);
  pdfjs.GlobalWorkerOptions.workerSrc = workerUrl;
  const task = pdfjs.getDocument({
    data: new Uint8Array(await file.arrayBuffer()),
    cMapUrl: "/pdfjs-cmaps/",
    cMapPacked: true,
  });
  const doc = await task.promise;
  let text = "";
  for (let i = 1; i <= doc.numPages && text.length < MAX_TEXT; i++) {
    const page = await doc.getPage(i);
    const content = await page.getTextContent();
    for (const it of content.items) {
      if ("str" in it) text += it.str + (it.hasEOL ? "\n" : "");
    }
    text += "\n";
  }
  const pages = doc.numPages;
  await task.destroy();
  return {
    pages,
    text: fixRadicals(text)
      .replace(/\n{2,}/g, "\n")
      .trim()
      .slice(0, MAX_TEXT),
  };
}
