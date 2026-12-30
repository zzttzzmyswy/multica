import { afterEach, describe, expect, it } from "vitest";
import { Editor } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { Markdown } from "@tiptap/markdown";
import { BlockMathExtension, InlineMathExtension } from "./math";
import { createDocumentCodec } from "../schema/codec";
import { createMarkedInstance } from "../schema";

const FINANCE_TEXT =
  "Revenue increased from $100~$120 in Q1 to $140~$160 in Q2.";

interface JsonNode {
  type?: string;
  attrs?: Record<string, unknown>;
  content?: JsonNode[];
}

function makeEditor() {
  const element = document.createElement("div");
  document.body.appendChild(element);
  return new Editor({
    element,
    extensions: [
      StarterKit,
      BlockMathExtension,
      InlineMathExtension,
      Markdown.configure({
        indentation: { style: "space", size: 3 },
        marked: createMarkedInstance(),
      }),
    ],
  });
}

function findAll(node: JsonNode, type: string, acc: JsonNode[] = []): JsonNode[] {
  if (node.type === type) acc.push(node);
  for (const child of node.content ?? []) findAll(child, type, acc);
  return acc;
}

function unescapeMarkdownSyntax(md: string): string {
  return md.replace(/\\([\\`*_[\]~])/g, "$1");
}

function typeText(editor: Editor, text: string) {
  for (const ch of text) {
    const { from, to } = editor.state.selection;
    const handled = editor.view.someProp("handleTextInput", (handler) =>
      handler(editor.view, from, to, ch, () => editor.state.tr),
    );
    if (!handled) editor.view.dispatch(editor.state.tr.insertText(ch, from, to));
  }
}

let editor: Editor | null = null;

afterEach(() => {
  editor?.destroy();
  editor = null;
  document.body.innerHTML = "";
});

describe("math editor extension", () => {
  it("keeps typed single-dollar amounts as literal text", () => {
    editor = makeEditor();

    typeText(editor, FINANCE_TEXT);

    expect(findAll(editor.getJSON() as JsonNode, "inlineMath")).toHaveLength(0);
    expect(editor.getText()).toBe(FINANCE_TEXT);
    expect(unescapeMarkdownSyntax(editor.getMarkdown().trim())).toBe(FINANCE_TEXT);
  });

  it("parses single-dollar markdown as literal text", () => {
    editor = makeEditor();

    editor.commands.setContent(FINANCE_TEXT, { contentType: "markdown" });

    expect(findAll(editor.getJSON() as JsonNode, "inlineMath")).toHaveLength(0);
    expect(editor.getText()).toBe(FINANCE_TEXT);
    expect(unescapeMarkdownSyntax(editor.getMarkdown().trim())).toBe(FINANCE_TEXT);
  });

  it.each([
    "Revenue ≈ $120/mo gross (~$85 net of fees), 12 active subscriptions",
    "Budget is $50 and $60",
    "echo $HOME/$PATH && PATH=$HOME/bin:$PATH",
    'Use "$HOME" and "${PATH}" with $MULTICA_CLI_PATH',
  ])("keeps currency and shell text literal on markdown load: %s", (text) => {
    editor = makeEditor();
    editor.commands.setContent(text, { contentType: "markdown" });
    expect(findAll(editor.getJSON() as JsonNode, "inlineMath")).toHaveLength(0);
  });

  it("parses and round-trips strict single-dollar inline math without corrupting LaTeX", () => {
    editor = makeEditor();
    const markdown =
      "**DDR 带宽 $\\text{BW}_{\\text{DDR}}$** 和 **固定开销 $T_{\\text{oh}}$ / 拐点 $B^*$**";

    editor.commands.setContent(markdown, { contentType: "markdown" });

    const inlines = findAll(editor.getJSON() as JsonNode, "inlineMath");
    expect(inlines.map((n) => n.attrs?.expression)).toEqual([
      "\\text{BW}_{\\text{DDR}}",
      "T_{\\text{oh}}",
      "B^*",
    ]);
    // Every LaTeX expression survives verbatim (no backslash/underscore escaping),
    // and re-parsing the saved Markdown is idempotent.
    const saved = editor.getMarkdown().trim();
    expect(saved).toContain("$\\text{BW}_{\\text{DDR}}$");
    expect(saved).toContain("$T_{\\text{oh}}$");
    expect(saved).toContain("$B^*$");
    editor.commands.setContent(saved, { contentType: "markdown" });
    expect(editor.getMarkdown().trim()).toBe(saved);
  });

  it("round-trips inline math and currency safely through the collab document codec", () => {
    const codec = createDocumentCodec();
    const markdown = [
      "带宽$\\text{BW}_{\\text{DDR}}$满足 $B^* \\approx \\mathbf{89}$。",
      "",
      "Revenue ≈ $120/mo gross (~$85 net of fees) with $HOME/$PATH.",
    ].join("\n");

    const ydoc = codec.createYDoc(markdown);
    const saved = codec.ydocToMarkdown(ydoc);
    expect(saved).toContain("$\\text{BW}_{\\text{DDR}}$");
    expect(saved).toContain("$B^* \\approx \\mathbf{89}$");
    expect(unescapeMarkdownSyntax(saved)).toContain("$120/mo gross (~$85 net of fees)");
    expect(unescapeMarkdownSyntax(saved)).toContain("$HOME/$PATH");
  });

  it("still parses explicit display math blocks", () => {
    editor = makeEditor();
    const markdown = "$$\nx^2 + y^2 = z^2\n$$";

    editor.commands.setContent(markdown, { contentType: "markdown" });

    const blocks = findAll(editor.getJSON() as JsonNode, "blockMath");
    expect(blocks).toHaveLength(1);
    expect(blocks[0]?.attrs?.expression).toBe("x^2 + y^2 = z^2");
    expect(editor.getMarkdown().trim()).toBe(markdown);
  });
});
