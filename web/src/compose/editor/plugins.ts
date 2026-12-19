import {
  BlockquotePlugin,
  BoldPlugin,
  ItalicPlugin,
  StrikethroughPlugin,
  UnderlinePlugin,
} from "@platejs/basic-nodes/react";
import { LinkPlugin } from "@platejs/link/react";
import { ListPlugin, TaskListPlugin } from "@platejs/list-classic/react";
import { type AnyPluginConfig, createSlatePlugin, NodeApi } from "platejs";
import { createPlatePlugin, PlateElement, type PlateElementProps } from "platejs/react";
import React from "react";
import { deserialize, IMAGE_SRC, safeHref, toHTML } from "./html";

/** The clipboard's picture types Go accepts: sniffed png/jpeg/gif/webp, 512 KB each. */
const PASTE_IMAGE_TYPES = ["image/png", "image/jpeg", "image/gif", "image/webp"];
const PASTE_IMAGE_MAX = 512 * 1024;
const PASTE_IMAGES_MAX = 4;
export type PasteImageError = "format" | "too_large" | "too_many";

/** A pasted image block (url is a data: URL), like the signature editor's. */
function ImageElement(props: PlateElementProps) {
  return React.createElement(
    PlateElement,
    props,
    React.createElement("img", {
      src: String(props.element.url),
      alt: "",
      contentEditable: false,
      className: "max-w-full select-none",
    }),
    props.children,
  );
}

/** Compose's image node: accepts only the data: URLs Go stores as body assets. */
export const ComposeImagePlugin = createPlatePlugin({
  key: "img",
  node: { isElement: true, isVoid: true, component: ImageElement },
  parsers: {
    html: {
      deserializer: {
        rules: [{ validNodeName: "IMG" }],
        parse: ({ element }) => {
          const url = element.getAttribute("src") ?? "";
          return IMAGE_SRC.test(url) ? { type: "img", url } : undefined;
        },
      },
    },
  },
});

/**
 * Owns paste and drop: nothing reaches Plate's parsers or Slate's fragment insert. A Slate
 * fragment (copied from an editor) is written through toHTML, which keeps only the format set;
 * HTML takes fromHTML's path (inert parse, loaders stripped); when that yields nothing, the plain
 * text goes in as paragraphs. Files are not taken.
 */
export const SafePastePlugin = createSlatePlugin({ key: "safePaste" }).overrideEditor(
  ({ editor }) => ({ transforms: { insertData: (data: DataTransfer) => insertTextData(editor, data) } }),
);

/**
 * The compose editor's paste: a local screenshot on the clipboard (image/* file) becomes a data:
 * URL inserted as an img node at the caret; anything else follows the safe text/HTML path. A
 * rejected image calls onError and nothing is inserted. Files are read as data: URLs locally —
 * no remote fetch — and Go strips their metadata and stores them as cid: assets on save.
 */
export function createComposePastePlugin(
  onError: (e: PasteImageError) => void,
): AnyPluginConfig {
  return createSlatePlugin({ key: "safePaste" }).overrideEditor(({ editor }) => ({
    transforms: {
      async insertData(data: DataTransfer) {
        const files = Array.from(data.files ?? []).filter((f) => f.type.startsWith("image/"));
        if (files.length) {
          const existing = editor.children.filter(
            (n) => (n as { type?: string }).type === "img",
          ).length;
          const room = PASTE_IMAGES_MAX - existing;
          if (room <= 0) {
            onError("too_many");
            return;
          }
          let added = 0;
          for (const file of files.slice(0, room)) {
            if (!PASTE_IMAGE_TYPES.includes(file.type)) {
              onError("format");
              continue;
            }
            if (file.size > PASTE_IMAGE_MAX) {
              onError("too_large");
              continue;
            }
            const url = await readAsDataURL(file);
            if (url && IMAGE_SRC.test(url)) {
              editor.tf.insertNodes({ type: "img", url, children: [{ text: "" }] });
              added++;
            } else {
              onError("format");
            }
          }
          if (files.length > room) onError("too_many");
          if (added) return;
          // Every file was rejected but there may still be text on the clipboard.
          if (files.length === 0) insertTextData(editor, data);
          return;
        }
        insertTextData(editor, data);
      },
    },
  }));
}

function readAsDataURL(file: File): Promise<string> {
  return new Promise((resolve) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result ?? ""));
    r.onerror = () => resolve("");
    r.readAsDataURL(file);
  });
}

function insertTextData(editor: Parameters<typeof deserialize>[0], data: DataTransfer) {
  let html = data.getData("text/html");
  const fragment = data.getData("application/x-slate-fragment");
  if (fragment) {
    try {
      html = toHTML(JSON.parse(decodeURIComponent(atob(fragment))));
    } catch {}
  }
  const nodes = html ? deserialize(editor, html) : [];
  if (nodes.some((n) => NodeApi.string(n) !== "")) {
    editor.tf.insertFragment(nodes);
    return;
  }
  const text = data.getData("text/plain");
  if (!text) return;
  // The caret's marks (the leaf's, or what the user toggled, {} included) for every line:
  // insertBreak clears them, and the new line would take the split leaf's instead.
  const marks = editor.api.marks() ?? {};
  text.split(/\r\n|\r|\n/).forEach((line, i) => {
    if (i) editor.tf.insertBreak();
    if (line) {
      editor.marks = { ...marks };
      editor.tf.insertText(line);
    }
  });
}

/** Links of the forms safeHref accepts only. */
export const linkPlugin = LinkPlugin.configure({
  render: { as: "a" },
  options: { allowedSchemes: ["http", "https", "mailto"], isUrl: (u: string) => !!safeHref(u) },
});

/** ⌘K's selection marked while its popover has focus (Editor's `held` decoration); never saved. */
export const HeldPlugin = createPlatePlugin({
  key: "held",
  node: { isLeaf: true, props: { className: "bg-border" } },
});

export const FontSizePlugin = createPlatePlugin({
  key: "fontSize",
  node: { isLeaf: true },
  render: {
    node: ({ children, leaf }) =>
      React.createElement(
        "span",
        { style: { fontSize: (leaf as Record<string, unknown>).fontSize as string } },
        children,
      ),
  },
  parsers: {
    html: {
      deserializer: {
        rules: [{ validStyle: { fontSize: "*" } }],
        parse: ({ element }) => ({ fontSize: element.style.fontSize }),
      },
    },
  },
});

export const FontFamilyPlugin = createPlatePlugin({
  key: "fontFamily",
  node: { isLeaf: true },
  render: {
    node: ({ children, leaf }) =>
      React.createElement(
        "span",
        { style: { fontFamily: (leaf as Record<string, unknown>).fontFamily as string } },
        children,
      ),
  },
  parsers: {
    html: {
      deserializer: {
        rules: [{ validStyle: { fontFamily: "*" } }],
        parse: ({ element }) => ({ fontFamily: element.style.fontFamily }),
      },
    },
  },
});

/**
 * The compose page formats: paragraph (core), bold, italic, underline, strikethrough,
 * font size, font family, link, bulleted and numbered list (list-classic ul/ol/li/lic),
 * block quote.
 */
export const plugins: AnyPluginConfig[] = [
  BoldPlugin,
  ItalicPlugin,
  UnderlinePlugin,
  StrikethroughPlugin,
  FontSizePlugin,
  FontFamilyPlugin,
  linkPlugin,
  ListPlugin.configurePlugin(TaskListPlugin, { enabled: false }),
  BlockquotePlugin,
  SafePastePlugin,
  ComposeImagePlugin,
  HeldPlugin,
];

/** Compose's plugin set: the safe paste also accepts local screenshots, reporting rejects. */
export function composePlugins(onImageError: (e: PasteImageError) => void): AnyPluginConfig[] {
  return plugins.map((p) =>
    p === SafePastePlugin ? createComposePastePlugin(onImageError) : p,
  );
}
