# symod: design

## Principles
- **Data first:** dense, readable tables and timelines. No decoration, few cards, little empty space.
- **Calm UI, loud signals:** a neutral interface; color only means something (span kind, status, slowness).
- **Fast:** instant navigation, keyboard shortcuts (`j`/`k` to move, `/` to search, `Esc` to go back), no spinners when data is cached.
- **Dark and light** are equal citizens and follow the system by default.

## Typography
- **UI:** Inter, 13 px base for tables, 14 px for text.
- **Data:** JetBrains Mono for IDs, JSON, prompts, durations, and token counts with tabular numbers.
- Fonts are bundled with `@fontsource` (no Google Fonts CDN), so the UI works offline and self-hosted.

## Colors
Neutral base: Tailwind `zinc`. Accent: **teal**, distinct from the usual AI violet and blue.

| Token | Light | Dark | Use |
|---|---|---|---|
| background | `#ffffff` | `#09090b` (zinc-950) | page |
| surface | `#fafafa` (zinc-50) | `#18181b` (zinc-900) | panels, table header |
| border | `#e4e4e7` (zinc-200) | `#27272a` (zinc-800) | lines |
| text | `#18181b` (zinc-900) | `#fafafa` (zinc-50) | main text |
| muted text | `#71717a` (zinc-500) | `#a1a1aa` (zinc-400) | labels, timestamps |
| **accent** | `#0d9488` (teal-600) | `#2dd4bf` (teal-400) | links, selection, focus, primary button |

### Span kinds (timeline bars, badges)
| Kind | Color | |
|---|---|---|
| LLM | violet `#8b5cf6` | the model thinking |
| Tool | amber `#f59e0b` | actions (the key differentiator, so it should stand out) |
| Chain / Agent | sky `#0ea5e9` | orchestration |
| Retriever | emerald `#10b981` | data lookup |
| Other / unknown | zinc `#a1a1aa` | generic spans |

Kinds are also shown with an icon and a label, never by color alone (colorblind-safe).

### Status
- Error: red `#ef4444`, shown as a red bar edge plus an error icon.
- OK: no color (the default stays calm).
- Slow: latency text in amber above a threshold (later: configurable).

## Layout
- **Left sidebar** (collapsible): Dashboard (home), Traces, Sessions, Evals (shown as "soon"), later Settings.
- **Dashboard:** a range picker (24 hours, 7 days, 30 days) next to the title, plus the project selector.
  - KPI tiles: cost, tokens, traces, error rate, p50/p95 latency. Each shows the change against the previous window in neutral ink, because more cost or traffic is not good or bad by itself.
  - Three stacked bar charts: cost, tokens (input/output) and traces (OK/errors). Each has a hover tooltip and a Table toggle.
  - Tables: by model, by project, and the most expensive traces.
  - Chart colors: cost is the accent; input tokens blue `#257de0` (dark `#338ced`); output tokens orange `#f47230` (dark `#e76624`), a pair validated for colorblind separation; OK traces zinc; errors danger red. The orange is under 3:1 on white, so every chart has a table view.
- **Top bar:** project selector (`service.name`) and a live indicator (auto-refresh on/paused).
- **Trace list:** a full-width table (time, name, duration, tokens, status, model). New traces appear at the top with a subtle highlight. Clicking a row opens the detail view.
- **Sessions:** a table of sessions (last activity, ID, project, turns, duration, tokens, cost, errors). A session opens as a chat-like thread: one block per turn with its time, duration, tokens, cost, model and an "Open trace" link, as in a chat app: the user message on the right, as a narrower bubble, and the answer (or the error, in red) on the left, full width. The trace header links back to its session.
- **Trace detail:** a split view.
  - Left: the **timeline**, a tree with waterfall bars (indent = nesting, bar = duration, color = kind).
  - Right: the **span panel**, with tabs Input, Output, Attributes. Chat messages render as bubbles, tool calls as `name(args) → result`, and JSON is collapsible. Truncated payloads show a "truncated" badge with the original size.
- URLs are shareable (`/traces/:id?span=:spanId`).

## Components
shadcn/ui (Radix) themed with the tokens above: Table, Tabs, Badge, Tooltip, Resizable panels, Command palette (`⌘K`), Sheet. Icons: lucide-react.

## Better than Langfuse (targets)
1. A timeline that reads like an agent loop: LLM → tool → LLM steps, with tool calls highlighted.
2. Instant: no page reloads, keyboard-first.
3. A clean empty state: shows the `OTEL_EXPORTER_OTLP_ENDPOINT` snippet to copy, so the first trace arrives in a minute.
