import { describe, expect, it } from "vitest";
import { render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Markdown } from "@multica/ui/markdown";
import { ReadonlyContent } from "./readonly-content";
import { RichContent } from "../rich-content";

function renderWithQuery(ui: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
}

// Prose with two dollar amounts and `~` (approximately) markers. With
// remark-math's default single-dollar parsing, everything between the two
// `$` signs is swallowed into a KaTeX inline-math span and rendered in an
// italic math font, with `~` treated as a TeX non-breaking space.
const FINANCE_TEXT =
  "Revenue ≈ $120/mo gross (~$85 net of fees), 12 active subscriptions";

const SCREENSHOT_TABLE = [
  "| 物理指标 | 理论峰 | 实硅上限 |",
  "| --- | --- | --- |",
  "| **DDR 带宽 $\\text{BW}_{\\text{DDR}}$**（4ch LPDDR5X-8533） | `136.53 GB/s` | SoC 4c `120.0 GB/s` |",
  "| **TIU BF16 算力 $C_{\\text{TIU}}$**（4 核 @ 1.0 GHz） | `32.77 TFLOPS` | `22.12 TFLOPS` |",
  "| **双芯 C2C 带宽 $\\text{BW}_{\\text{C2C}}$**（PCIe Gen4 ×4） | `7.88 GB/s` | 固定握手 $t_{\\text{hs}} = \\mathbf{1.75\\,\\mu\\text{s}}$ |",
  "| **固定开销 $T_{\\text{oh}}$ / 拐点 $B^*$** | $T_{\\text{oh}} \\approx 0$ / $B^* \\approx \\mathbf{89}$ | 单次 launch `0.17 ms` / $B^* \\approx \\mathbf{68}$ |",
].join("\n");

const NON_MATH_CASES = [
  FINANCE_TEXT,
  "Price range $100~$120 and $140~$160",
  "Budget is $50 and $60 total",
  "European format: 100$, 200$",
  "Currency prefix US$100 to US$200",
  "Shell vars: $HOME / $PATH / $MULTICA_CLI_PATH",
  "Joined shell vars: echo $HOME/$PATH and PATH=$HOME/bin:$PATH",
  'Quoted shell vars: "$HOME" "$PATH" and "${HOME}/${PATH}"',
  "Escaped dollars: \\$x\\$ and \\$100\\$",
  "Spaces inside dollars: $ x + y $",
  "Code span: `$E = mc^2$` and `$B^*$`",
  "```sh\necho $HOME $B*$\n```",
  "Line one $50\nLine two $60",
];

describe("dollar amounts in markdown", () => {
  it("Markdown renders $ amounts as plain text, not inline math", () => {
    const { container } = render(<Markdown>{FINANCE_TEXT}</Markdown>);
    expect(container.querySelector(".katex")).toBeNull();
    expect(container.textContent).toContain(
      "$120/mo gross (~$85 net of fees)",
    );
  });

  it("ReadonlyContent renders $ amounts as plain text, not inline math", () => {
    const { container } = render(<ReadonlyContent content={FINANCE_TEXT} />);
    expect(container.querySelector(".katex")).toBeNull();
    expect(container.textContent).toContain(
      "$120/mo gross (~$85 net of fees)",
    );
  });

  it.each(NON_MATH_CASES)(
    "keeps non-math dollar syntax as plain text in both renderers: %s",
    (input) => {
      const rich = render(<ReadonlyContent content={input} />);
      expect(rich.container.querySelector(".katex")).toBeNull();
      rich.unmount();

      const md = render(<Markdown>{input}</Markdown>);
      expect(md.container.querySelector(".katex")).toBeNull();
      md.unmount();
    },
  );

  it("still renders explicit $$ display math", () => {
    const { container } = render(<Markdown>{"$$\nE = mc^2\n$$"}</Markdown>);
    expect(container.querySelector(".katex")).not.toBeNull();
  });
});

describe("strict single-dollar inline math rendering", () => {
  it("renders table formulas with bold, inline code, and CJK in ReadonlyContent", () => {
    const { container } = renderWithQuery(<ReadonlyContent content={SCREENSHOT_TABLE} />);
    const katexNodes = container.querySelectorAll(".katex");
    expect(katexNodes.length).toBe(9);
    // Bold cells stay wrapped in <strong> even when formulas contain `*` (`$B^*$`)
    const strongTexts = Array.from(container.querySelectorAll("strong")).map(
      (el) => el.textContent ?? "",
    );
    expect(strongTexts.some((t) => t.includes("DDR 带宽"))).toBe(true);
    expect(strongTexts.some((t) => t.includes("固定开销") && t.includes("拐点"))).toBe(true);
    // No leaked raw LaTeX tokens
    expect(container.textContent).not.toContain("$\\text{BW}");
    expect(container.textContent).not.toContain("$B^*$");
  });

  it("renders table formulas in @multica/ui Markdown", () => {
    const { container } = render(<Markdown mode="full">{SCREENSHOT_TABLE}</Markdown>);
    expect(container.querySelectorAll(".katex").length).toBe(9);
    expect(container.textContent).not.toContain("$\\text{BW}");
  });

  it("renders CJK-adjacent single-dollar inline math", () => {
    const input = "带宽$\\text{BW}$与算力$C_{\\text{TIU}}$，当$B < B^*$时，**带宽 $\\text{BW}$**测试";
    const { container } = render(<ReadonlyContent content={input} />);
    expect(container.querySelectorAll(".katex").length).toBe(4);
    expect(container.querySelector("strong")).not.toBeNull();
    expect(container.textContent).toContain("带宽");
    expect(container.textContent).toContain("测试");
    expect(container.textContent).not.toContain("$\\text{BW}$");
  });

  it("renders inline math alongside currency amounts on the same line", () => {
    const input = "Budget $100 (approx $85) when $N = 10$ nodes, 成本 $50（$\\alpha = 0.5$）。";
    const { container } = render(<ReadonlyContent content={input} />);
    expect(container.querySelectorAll(".katex").length).toBe(2);
    expect(container.textContent).toContain("$100 (approx $85)");
    expect(container.textContent).toContain("$50");
  });

  it("supports escaped \\$ and comparison operators inside inline math and highlights", () => {
    const input = "Price sum $\\$5 + \\$3 = \\$8$, inequality $x < y$ and ==$a == b$==.";
    const { container } = render(<ReadonlyContent content={input} />);
    expect(container.querySelectorAll(".katex").length).toBe(3);
    const mark = container.querySelector("mark");
    expect(mark).not.toBeNull();
    expect(mark?.querySelector(".katex")).not.toBeNull();
  });

  it("handles streaming partial and completed single-dollar math cleanly", () => {
    const partial = "第一段 $x = 1$\n\n第二段带宽 $\\text{BW";
    const { container, rerender } = render(
      <RichContent content={partial} phase="streaming" />,
    );
    expect(container.querySelectorAll(".katex").length).toBe(1);
    expect(container.textContent).toContain("$\\text{BW");

    const settled = "第一段 $x = 1$\n\n第二段带宽 $\\text{BW}_{\\text{DDR}}$";
    rerender(<RichContent content={settled} phase="settled" />);
    expect(container.querySelectorAll(".katex").length).toBe(2);
    expect(container.textContent).not.toContain("$\\text{BW");
  });
});
