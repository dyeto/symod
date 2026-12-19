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
- **Logo:** a flow going through an eye (a line through the pupil, between two eyelids): symod watches what goes through the agent. In a teal rounded square in the app and the README (`docs/images/logo.svg`); without the square for the favicon, where it reads better at 16 px, in a teal that follows the system theme.
- **Left sidebar** (collapsible): three zones. Top: logo, name and the collapse button (shortcut `[`); collapsed, only the logo shows and turns into the expand button on hover. Middle: Dashboard (home), Traces, Sessions, then an **Evaluation** section (small grey uppercase title; a thin line when collapsed) with Scores and Experiments. Bottom: Settings (a direct link), then, with auth on, the user: avatar, display name with the username below in grey (as is, it may be an e-mail), and the log out button on the right. Collapsed: the Settings icon, the avatar (name in a tooltip) and the log out icon, stacked.
- **Dashboard:** a range picker (24 hours, 7 days, 30 days) next to the title, plus the project selector.
  - KPI tiles: cost, tokens, traces, error rate, p50/p95 latency. Each shows the change against the previous window in neutral ink, because more cost or traffic is not good or bad by itself.
  - Three stacked bar charts: cost, tokens (input/output) and traces (OK/errors). Each has a hover tooltip and a Table toggle.
  - Tables: by model, by project, by tool, and the most expensive traces. By tool: calls, failure rate (with the count), average and p95 duration of the 50 most called tools, sortable by any of them; a row opens the trace list filtered on the traces where that tool failed (or that called it, when it never failed). Layout: three charts in a row from 1280 px, stacked below; by tool and the most expensive traces side by side from 1536 px, where the traces table leaves out project and model. Table rows stay on one line: the name column cuts long names (full name on hover), the share bars hide between 1024 and 1280 px, and a card scrolls sideways if it is still too narrow. Below 768 px, the range picker shows 24h, 7d, 30d.
  - Chart colors: cost is the accent; input tokens blue `#257de0` (dark `#338ced`); output tokens orange `#f47230` (dark `#e76624`), a pair validated for colorblind separation; OK traces zinc; errors danger red. The orange is under 3:1 on white, so every chart has a table view.
- **Scores** (`/scores`): the range picker and project selector as on the dashboard, and one table: name, number of scores, value (average, or share of true for booleans), change against the previous window, labels (the 3 most frequent with their share; all on hover), and which way is better (Higher, Lower, Neither; saved for the instance). The change is green when better and red when worse, with an arrow, and grey for "Neither" (in points for booleans). Below 1024 px the labels column hides, below 768 px the direction too. A row opens the score (`/scores/:name`): a line of numbers and links to the trace list (all scored traces, the false ones, the lowest 10%), a bar chart per bucket: for numbers the average (bars go below zero for negative averages; a bucket with scores but an average of 0 shows a thin line on the zero axis), for booleans stacked true and false counts (first two categorical slots, not good/bad colors, since false may be the good answer), with the share of true in the tooltip and the table, and for labels a stacked chart with the distribution table beside it (a label opens its traces). Each chart has a table view. No scores at all: how to send one, with a Python example. Scores only on traces older than the window: says so, with buttons for the longer windows. Changing the project stays on the Scores page (as on the dashboard).
  - Label colors: eight validated categorical slots (`--cat-1`…`--cat-8`, slots 1 and 2 are the input/output pair), in order of frequency; past eight, "other" in zinc. Four are under 3:1 on white, so the charts have a legend, a table view and the distribution table. Better is `--good` (green-700 / green-400), worse is danger.
- **Experiments** (`/experiments`): one full-width table like Sessions, most recent first: a checkbox, name, project, items, started, duration, errors, cost, p95, the experiment's own scores as chips, then one column per item score (average, share of true, or the most frequent label with its share; the table scrolls sideways). Tick two and **Compare** (top right) opens the comparison, the older one as A. Changing the project stays on the list. No experiments: a Python example with plain OpenTelemetry.
- **Experiment** (`/experiments/:name`): a line of numbers (project, items, traces when there are retries, errors, cost, p50, p95, started and how long it took), the experiment's scores as chips, an "Item scores" card (count, value, labels, which way is better), then the items, 50 at a time, sorted and searched on the server: item ID (with `×n` linking to its runs when retried), input, output, one column per score (value and label, explanation on hover), duration, cost, status. Every column sorts (items without the sorted score last); a search box finds item IDs; "Show 50 more" loads the next ones; a row opens the trace. Traces without an item ID are listed apart.
- **Compare** (`/experiments/compare?a=&b=&tab=`): a heading always shows A (`--cat-1`) and B (`--cat-2`) with their date and item count, a Swap button between them (swaps `a` and `b` in the URL), and the items in both or in one only. Every change reads B compared to A, and the "Item by item" title says so. Below it, two real tabs (a row of labels, the active one underlined in the accent color; not a switch in the top bar, so they are easy to find), the active one in the URL:
  - **Overview**: "Item by item", one bar per score with the items worse (red, left), the same (grey) and better (green, right), the counts written beside it; a score name opens the Items tab ranked by it. Then one card per group, each with its own Chart / Table toggle: "Experiment scores", "Item scores" (average, share of true or labels), "Runs" (items, errors, cost, p50, p95); a group without rows has no card. Inside, one small card per metric with two bars A and B on the card's own scale and the change, green when better and red when worse, with an arrow. Label-only scores get one 100% bar per experiment, labels in slots 3 to 8 (1 and 2 mean A and B).
  - **Items**: the 25 items in both ranked by the server (`sort=` in the URL): most scores worse first by default, then most better, one score's change (worst or best first), duration, cost, or item ID; a search by item ID; "Show 25 more". Each row: input, each score `a → b` colored by direction, duration and cost of B with the change, links to both traces (red when failed). The items in one experiment only follow, 25 at a time.
- **Trace page:** a trace of an experiment shows its name and item next to the session, linking to the experiment.
- **Score chips:** name in grey, then the value (`4`, `✓`, `✗`) and the label in the text color; a dot when there is an explanation. Hover shows the explanation and who scored; a click opens the traces with the same value. On the trace page they sit in a "Scores" row under the header numbers (trace scores); span scores sit in the span panel under its numbers.
- **Top bar:** project selector (`service.name`) and a live indicator (auto-refresh on/paused).
- **Trace list:** a full-width table (time, name, project, duration, steps, tokens, cost, model, status). A search box next to the status filter finds traces whose name, session or model contains the text (case ignored), or whose ID starts with it; it updates the URL (`?q=`) once typing pauses, and Escape clears it. Columns hide by the width of the table itself (container queries, since the sidebar takes a varying share of the screen), so the name keeps about 200 px: under 512 px only time, name and status; then duration, cost (576), tokens (672), project (896), steps (1024), model (1280). A tool filter (from the dashboard), an experiment filter (from an experiment, with its item when opened from `×n`) and a score filter (from the Scores page or a score chip, e.g. `correctness ≤ 2`) show as removable chips next to the status filter. New traces appear at the top with a subtle highlight. Clicking a row opens the detail view.
- **Sessions:** a table of sessions (last activity, ID, project, turns, duration, tokens, cost, errors). A session opens as a chat-like thread: one block per turn with its time, duration, tokens, cost, model and an "Open trace" link, as in a chat app: the user message on the right, as a narrower bubble, and the answer (or the error, in red) on the left, full width. Between the two, when the turn used tools, one bordered line lists them by name with the number of calls (the first 4 tools, then "+N more"; a failed tool is always named, in red), and the number of LLM calls. It is closed by default; open, it shows one line per call, in order: `name(args) → result` cut to the width (or the error, in red), and the duration. The whole line links to that span in the trace. The trace header links back to its session.
- **Trace detail:** a split view.
  - Left: the **timeline**, a tree with waterfall bars (indent = nesting, bar = duration, color = kind).
  - **Graph** (a switch above the timeline, `?view=graph` in the URL) replaces the timeline with the steps of the agent, top to bottom from Start to End. A step is a call (LLM, tool, retrieval…) or a node of the user's LangGraph graph; spans that only wrap a step are not drawn. Steps that overlap in time are side by side. Past 4 steps at the same level, they go on several staggered lines, the busiest first, and edges pass between the nodes. Arrowheads follow the curve of their edge. A sub-agent is a node followed by its own steps, marked "in <agent>". Only the paths taken are shown, not the branches that never ran.
    - Two modes, remembered in the browser: **Aggregated** (default), one node per step with its totals, loops drawn as loops and `×N` on the edges taken several times; **Expanded**, one node per call, in order (up to 300 calls).
    - A node shows its kind, name, number of calls, time, tokens, cost and failures (red). The bar at its bottom is its part of the time of all steps; the longest is marked "slowest".
    - Clicking a node opens its first call in the span panel; with several calls, a "Calls" row under the graph opens any of them. Zoom buttons at the bottom right; by default the graph fits the width.
  - Right: the **span panel**, with tabs Input, Output, Attributes. Chat messages render as bubbles, tool calls as `name(args) → result`, and JSON is collapsible. Truncated payloads show a "truncated" badge with the original size.
- URLs are shareable (`/traces/:id?span=:spanId`).
- **Login and setup** (auth on): a centered card on the surface color, with the logo above. Login: username, password, and a hint to run `symod user set-password`. Setup (`/setup`): the setup token (filled in from the `?token=` link, or typed or pasted by hand, a pasted link works too), username (default `admin`), optional display name, password and confirmation. Errors show in a red box above the button.
- **Settings:** a side menu (a row of tabs on narrow screens), each section on its own URL under a title and description. Profile and API keys exist only with auth on; Preferences always (with auth off, it is the only section, with a note on how to turn auth on). Profile (`/settings/profile`): one narrow column with the display name and Save, the username (read-only), then Change password (current, new, confirm) below a separator. API keys (`/settings/api-keys`): the table of keys (name, prefix, created, last used) in a bordered box with Revoke, which asks for confirmation inline; revoked keys stay listed, greyed out with a "Revoked" badge, and can then be deleted (Delete, confirmed inline). "Create key" (top right) opens a dialog: a name, then the key shown once with a copy button and a warning, and how to use it with the Python SDK: the three environment lines (`SYMOD_BASE_URL`, `SYMOD_API_KEY` with the key, `SYMOD_PROJECT` set to the key name) and `symod.register()`, each with a copy button, then one line linking to the docs for another language or plain OpenTelemetry. Preferences (`/settings/preferences`): the theme as three cards (System, Light, Dark), saved in the browser.

## Components
shadcn/ui (Radix) themed with the tokens above: Table, Tabs, Badge, Tooltip, Resizable panels, Command palette (`⌘K`), Sheet. Icons: lucide-react.

Each theme sets `color-scheme`, so native controls and scrollbars follow it (without it Chrome draws light scrollbars in dark mode). Scrollbars are thin, in the border color, the muted color on hover; macOS overlay scrollbars are left as they are. The top bar gives way in this order when short of room: the project selector shrinks to its icon, "Live" to its dot; the page title keeps at least 96 px, and on a trace only the back arrow stays before its name.

## Better than Langfuse (targets)
1. A timeline that reads like an agent loop: LLM → tool → LLM steps, with tool calls highlighted.
2. Instant: no page reloads, keyboard-first.
3. A clean empty state: the Python SDK by default (`pip install "symod[langchain]"` and `symod.register(...)` for this server, plus the page's own call: `session_id` metadata on Sessions, `symod.score` on Scores, `symod.run_experiment` on Experiments), with the key note when auth is on and one line linking to the docs for another language or plain OpenTelemetry and HTTP.
