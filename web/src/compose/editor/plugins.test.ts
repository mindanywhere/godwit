import { createPlateEditor } from "platejs/react";
import { toHTML } from "./html";
import { composePlugins, type PasteImageError } from "./plugins";

const PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==";

function pngFile(size = 1): File {
  const bytes = Uint8Array.from(atob(PNG), (c) => c.charCodeAt(0));
  const padded = new Uint8Array(size < bytes.length ? bytes.length : size);
  padded.set(bytes);
  return new File([padded], "shot.png", { type: "image/png" });
}

function pasteData(files: File[]): DataTransfer {
  return {
    getData: () => "",
    files,
    types: files.length ? ["Files"] : [],
  } as unknown as DataTransfer;
}

async function paste(files: File[], errors: PasteImageError[]) {
  const e = createPlateEditor({ plugins: composePlugins((err) => errors.push(err)) });
  e.tf.select(e.api.end([]));
  await (e as unknown as { insertData(d: DataTransfer): Promise<void> }).insertData(pasteData(files));
  return toHTML(e.children);
}

describe("compose image paste", () => {
  it("inserts a local png as a data: image at the caret", async () => {
    const errors: PasteImageError[] = [];
    const html = await paste([pngFile()], errors);
    expect(errors).toEqual([]);
    expect(html).toContain('<img src="data:image/png;base64,');
    expect(html).toContain("<p>x</p>");
  });

  it("rejects a non-image type without inserting", async () => {
    const errors: PasteImageError[] = [];
    const file = new File([new Uint8Array([1])], "x.bmp", { type: "image/bmp" });
    const html = await paste([file], errors);
    expect(errors).toContain("format");
    expect(html).not.toContain("<img");
  });

  it("rejects an image over 512 KB", async () => {
    const errors: PasteImageError[] = [];
    const html = await paste([pngFile(512 * 1024 + 1)], errors);
    expect(errors).toContain("too_large");
    expect(html).not.toContain("<img");
  });

  it("reports too many when the body already has 4 images", async () => {
    const errors: PasteImageError[] = [];
    const e = createPlateEditor({ plugins: composePlugins((err) => errors.push(err)) });
    const existing = Array.from({ length: 4 }, () => ({
      type: "img",
      url: `data:image/png;base64,${PNG}`,
      children: [{ text: "" }],
    }));
    e.tf.setValue([...existing, { type: "p", children: [{ text: "x" }] }] as never);
    e.tf.select(e.api.end([]));
    await (e as unknown as { insertData(d: DataTransfer): Promise<void> }).insertData(
      pasteData([pngFile()]),
    );
    expect(errors).toContain("too_many");
    expect(toHTML(e.children).match(/<img /g)).toHaveLength(4);
  });
});
