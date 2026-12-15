import {
  Bot,
  Circle,
  Gauge,
  Link2,
  Search,
  Shield,
  Sparkles,
  Wrench,
  Binary,
  ArrowUpDown,
  type LucideIcon,
} from "lucide-react";
import type { Kind } from "./api";

export interface KindStyle {
  label: string;
  icon: LucideIcon;
  /** Tailwind classes for text and background in the kind's color. */
  text: string;
  bg: string;
  soft: string;
}

// Colors from DESIGN.md: LLM violet, tool amber, chain/agent sky,
// retriever (and embedding/reranker) emerald, anything else zinc.
const llm = { text: "text-kind-llm", bg: "bg-kind-llm", soft: "bg-kind-llm/12" };
const tool = { text: "text-kind-tool", bg: "bg-kind-tool", soft: "bg-kind-tool/15" };
const chain = { text: "text-kind-chain", bg: "bg-kind-chain", soft: "bg-kind-chain/12" };
const retr = { text: "text-kind-retriever", bg: "bg-kind-retriever", soft: "bg-kind-retriever/12" };
const other = { text: "text-kind-other", bg: "bg-kind-other", soft: "bg-kind-other/15" };

export const KINDS: Record<Kind, KindStyle> = {
  llm: { label: "LLM", icon: Sparkles, ...llm },
  tool: { label: "Tool", icon: Wrench, ...tool },
  agent: { label: "Agent", icon: Bot, ...chain },
  chain: { label: "Chain", icon: Link2, ...chain },
  retriever: { label: "Retriever", icon: Search, ...retr },
  embedding: { label: "Embedding", icon: Binary, ...retr },
  reranker: { label: "Reranker", icon: ArrowUpDown, ...retr },
  guardrail: { label: "Guardrail", icon: Shield, ...other },
  evaluator: { label: "Evaluator", icon: Gauge, ...other },
  span: { label: "Span", icon: Circle, ...other },
};

export const kindStyle = (k: string): KindStyle => KINDS[k as Kind] ?? KINDS.span;
