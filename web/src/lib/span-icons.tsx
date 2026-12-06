import type { CSSProperties, JSX } from "react";
import {
  ArrowRightLeft,
  BookOpen,
  Bot,
  Brain,
  ClipboardCheck,
  Code,
  Cpu,
  Database,
  Drama,
  FilePen,
  FileText,
  Globe,
  ListChecks,
  MessageCircleQuestion,
  NotebookPen,
  Palette,
  Plug,
  Search,
  Server,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Target,
  Terminal,
  Workflow,
  Wrench,
  type LucideIcon,
} from "lucide-react";
import { DEVICONS, LOBE_ICONS, SIMPLE_ICONS } from "./brand-paths";
import { cn } from "./utils";

export interface IconSubject {
  kind?: "agent" | "model" | "tool" | "io" | "llm";
  name?: string;
  arg?: string;
  actor?: string;
  service?: string;
}

export interface IconInfo {
  id: string;
  label: string;
}

type Tone = "mono" | "muted" | "actor" | string | readonly [light: string, dark: string];

type Glyph =
  | { d: string; evenodd?: boolean }
  | { viewBox: string; parts: readonly (readonly [fill: string, d: string])[] }
  | { icon: LucideIcon };

interface Brand {
  label: string;
  glyph: Glyph;
  tone: Tone;
}

const si = (d: string): Glyph => ({ d });
const lobe = (d: string): Glyph => ({ d, evenodd: true });
const multi = (parts: readonly (readonly [string, string])[]): Glyph => ({ viewBox: "0 0 128 128", parts });
const lucide = (icon: LucideIcon): Glyph => ({ icon });

const S = SIMPLE_ICONS;

const BRANDS = {
  claude: { label: "Claude", glyph: si(S.claude), tone: "#D97757" },
  "claude-code": { label: "Claude Code", glyph: si(S.claudeCode), tone: "#D97757" },
  openai: { label: "OpenAI", glyph: lobe(LOBE_ICONS.openai), tone: "mono" },
  gemini: { label: "Gemini", glyph: si(S.gemini), tone: ["#7B61C9", "#A68FE0"] },
  meta: { label: "Meta", glyph: si(S.meta), tone: ["#0467DF", "#4C8DFF"] },
  mistral: { label: "Mistral", glyph: si(S.mistral), tone: "#FA520F" },
  deepseek: { label: "DeepSeek", glyph: si(S.deepseek), tone: ["#4D6BFE", "#7088FF"] },
  xai: { label: "xAI", glyph: lobe(LOBE_ICONS.grok), tone: "mono" },
  qwen: { label: "Qwen", glyph: lobe(LOBE_ICONS.qwen), tone: ["#615CED", "#8B87F5"] },
  perplexity: { label: "Perplexity", glyph: si(S.perplexity), tone: "#1FB8CD" },
  huggingface: { label: "Hugging Face", glyph: si(S.huggingface), tone: "#FFB000" },

  github: { label: "GitHub", glyph: si(S.github), tone: "mono" },
  git: { label: "Git", glyph: si(S.git), tone: "#F05032" },
  gitlab: { label: "GitLab", glyph: si(S.gitlab), tone: "#FC6D26" },
  notion: { label: "Notion", glyph: si(S.notion), tone: "mono" },
  figma: { label: "Figma", glyph: multi(DEVICONS.figma), tone: "mono" },
  slack: { label: "Slack", glyph: multi(DEVICONS.slack), tone: "mono" },
  linear: { label: "Linear", glyph: si(S.linear), tone: ["#5E6AD2", "#8F98EC"] },
  stripe: { label: "Stripe", glyph: si(S.stripe), tone: ["#635BFF", "#8A84FF"] },
  sentry: { label: "Sentry", glyph: si(S.sentry), tone: ["#362D59", "#B4A4DE"] },
  vercel: { label: "Vercel", glyph: si(S.vercel), tone: "mono" },
  supabase: { label: "Supabase", glyph: si(S.supabase), tone: "#3ECF8E" },
  postgres: { label: "Postgres", glyph: si(S.postgres), tone: ["#336791", "#6B9BD1"] },
  gdrive: { label: "Google Drive", glyph: si(S.googledrive), tone: "#1FA463" },
  gmail: { label: "Gmail", glyph: si(S.gmail), tone: "#EA4335" },
  gcal: { label: "Google Calendar", glyph: si(S.googlecalendar), tone: "#4285F4" },
  gdocs: { label: "Google Docs", glyph: si(S.googledocs), tone: "#4285F4" },
  gsheets: { label: "Google Sheets", glyph: si(S.googlesheets), tone: "#34A853" },
  atlassian: { label: "Atlassian", glyph: si(S.atlassian), tone: ["#0052CC", "#4C9AFF"] },
  jira: { label: "Jira", glyph: si(S.jira), tone: ["#0052CC", "#4C9AFF"] },
  confluence: { label: "Confluence", glyph: si(S.confluence), tone: ["#0052CC", "#4C9AFF"] },
  asana: { label: "Asana", glyph: si(S.asana), tone: "#F06A6A" },
  trello: { label: "Trello", glyph: si(S.trello), tone: ["#0052CC", "#4C9AFF"] },
  airtable: { label: "Airtable", glyph: si(S.airtable), tone: "#18BFFF" },
  discord: { label: "Discord", glyph: si(S.discord), tone: "#5865F2" },
  posthog: { label: "PostHog", glyph: si(S.posthog), tone: "#F9BD2B" },
  dropbox: { label: "Dropbox", glyph: si(S.dropbox), tone: ["#0061FF", "#4D90FF"] },
  mcp: { label: "MCP", glyph: si(S.mcp), tone: "mono" },

  npm: { label: "npm", glyph: si(S.npm), tone: "#CB3837" },
  node: { label: "Node.js", glyph: si(S.node), tone: "#5FA04E" },
  pnpm: { label: "pnpm", glyph: si(S.pnpm), tone: "#F69220" },
  yarn: { label: "Yarn", glyph: si(S.yarn), tone: "#2C8EBB" },
  bun: { label: "Bun", glyph: si(S.bun), tone: "mono" },
  deno: { label: "Deno", glyph: si(S.deno), tone: "mono" },
  typescript: { label: "TypeScript", glyph: si(S.typescript), tone: "#3178C6" },
  vite: { label: "Vite", glyph: si(S.vite), tone: "#9135FF" },
  vitest: { label: "Vitest", glyph: si(S.vitest), tone: ["#1F9D55", "#6ADB8F"] },
  cypress: { label: "Cypress", glyph: si(S.cypress), tone: ["#1F9D73", "#69D3A7"] },
  playwright: { label: "Playwright", glyph: lucide(Drama), tone: "#2EAD33" },
  chrome: { label: "Browser", glyph: si(S.googlechrome), tone: "#4285F4" },
  expo: { label: "Expo", glyph: si(S.expo), tone: "mono" },
  go: { label: "Go", glyph: si(S.go), tone: "#00ADD8" },
  python: { label: "Python", glyph: si(S.python), tone: ["#3776AB", "#5A9FD4"] },
  uv: { label: "uv", glyph: si(S.uv), tone: "#DE5FE9" },
  ruff: { label: "Ruff", glyph: si(S.ruff), tone: ["#8A9A00", "#D7FF64"] },
  poetry: { label: "Poetry", glyph: si(S.poetry), tone: "#60A5FA" },
  pytest: { label: "pytest", glyph: si(S.pytest), tone: "#0A9EDC" },
  rust: { label: "Rust", glyph: si(S.rust), tone: "mono" },
  swift: { label: "Swift", glyph: si(S.swift), tone: "#F05138" },
  gradle: { label: "Gradle", glyph: si(S.gradle), tone: ["#02303A", "#5FB0B7"] },
  apple: { label: "Xcode", glyph: si(S.apple), tone: "mono" },
  docker: { label: "Docker", glyph: si(S.docker), tone: "#2496ED" },
  kubernetes: { label: "Kubernetes", glyph: si(S.kubernetes), tone: ["#326CE5", "#5B8DEF"] },
  terraform: { label: "Terraform", glyph: si(S.terraform), tone: "#844FBA" },
  aws: { label: "AWS", glyph: lobe(LOBE_ICONS.aws), tone: "#FF9900" },
  gcloud: { label: "Google Cloud", glyph: si(S.googlecloud), tone: "#4285F4" },
  cloudflare: { label: "Cloudflare", glyph: si(S.cloudflare), tone: "#F38020" },
  firebase: { label: "Firebase", glyph: si(S.firebase), tone: "#FFA000" },
  netlify: { label: "Netlify", glyph: si(S.netlify), tone: ["#00A3A3", "#32E6E2"] },
  fly: { label: "Fly.io", glyph: si(S.fly), tone: ["#24175B", "#A78BFA"] },
  railway: { label: "Railway", glyph: si(S.railway), tone: "mono" },
  render: { label: "Render", glyph: si(S.render), tone: "mono" },
  digitalocean: { label: "DigitalOcean", glyph: si(S.digitalocean), tone: "#0080FF" },
  redis: { label: "Redis", glyph: si(S.redis), tone: "#FF4438" },
  mongodb: { label: "MongoDB", glyph: si(S.mongodb), tone: "#47A248" },
  sqlite: { label: "SQLite", glyph: si(S.sqlite), tone: ["#003B57", "#5FA8D3"] },

  maestro: { label: "Maestro", glyph: lucide(Smartphone), tone: "muted" },
  terminal: { label: "Terminal", glyph: lucide(Terminal), tone: "muted" },
  file: { label: "File", glyph: lucide(FileText), tone: "muted" },
  "file-edit": { label: "Edit", glyph: lucide(FilePen), tone: "muted" },
  search: { label: "Search", glyph: lucide(Search), tone: "muted" },
  web: { label: "Web", glyph: lucide(Globe), tone: "muted" },
  subagent: { label: "Agent", glyph: lucide(Bot), tone: "muted" },
  skill: { label: "Skill", glyph: lucide(Sparkles), tone: "muted" },
  todo: { label: "Todos", glyph: lucide(ListChecks), tone: "muted" },
  plan: { label: "Plan", glyph: lucide(ClipboardCheck), tone: "muted" },
  ask: { label: "Question", glyph: lucide(MessageCircleQuestion), tone: "muted" },
  memory: { label: "Memory", glyph: lucide(Brain), tone: "muted" },
  plug: { label: "MCP", glyph: lucide(Plug), tone: "muted" },
  tool: { label: "Tool", glyph: lucide(Wrench), tone: "muted" },
  model: { label: "Model", glyph: lucide(Cpu), tone: "muted" },
  io: { label: "I/O", glyph: lucide(ArrowRightLeft), tone: "muted" },

  "role-ops": { label: "Ops", glyph: lucide(Server), tone: "actor" },
  "role-product": { label: "Product", glyph: lucide(Target), tone: "actor" },
  "role-design": { label: "Design", glyph: lucide(Palette), tone: "actor" },
  "role-eng": { label: "Engineering", glyph: lucide(Code), tone: "actor" },
  "role-qa": { label: "QA", glyph: lucide(ShieldCheck), tone: "actor" },
  "role-orchestrator": { label: "Orchestrator", glyph: lucide(Workflow), tone: "actor" },
  "role-research": { label: "Research", glyph: lucide(BookOpen), tone: "actor" },
  "role-writer": { label: "Writer", glyph: lucide(NotebookPen), tone: "actor" },
  "role-data": { label: "Data", glyph: lucide(Database), tone: "actor" },
  agent: { label: "Agent", glyph: lucide(Bot), tone: "actor" },
} satisfies Record<string, Brand>;

type BrandId = keyof typeof BRANDS;

const brand = (id: BrandId, label: string = BRANDS[id].label): IconInfo => ({ id, label });

const MODEL_RULES: readonly (readonly [RegExp, BrandId])[] = [
  [/claude|anthropic|\b(opus|sonnet|haiku|fable)\b/, "claude"],
  [/(^|[/.:])(gpt|chatgpt|openai|o[1-9](?=-|$)|codex|davinci|text-embedding|whisper|dall-?e|tts-1)/, "openai"],
  [/gemini|gemma|palm|bard/, "gemini"],
  [/llama|\bmeta\b/, "meta"],
  [/mistral|mixtral|codestral|ministral|magistral|devstral|pixtral/, "mistral"],
  [/deepseek/, "deepseek"],
  [/grok|x-?ai\b/, "xai"],
  [/qwen|qwq/, "qwen"],
  [/sonar|perplexity|pplx/, "perplexity"],
];

const ROLE_RULES: readonly (readonly [BrandId, readonly string[]])[] = [
  ["role-orchestrator", ["orchestrator", "orchestrate", "lead", "coordinator", "planner", "manager", "main", "root", "supervisor"]],
  ["role-ops", ["ops", "operations", "devops", "sre", "infra", "infrastructure", "platform", "deploy"]],
  ["role-product", ["product", "pm", "pmm", "strategy"]],
  ["role-design", ["design", "designer", "ux", "ui", "brand"]],
  ["role-eng", ["eng", "engineer", "engineering", "dev", "developer", "coder", "code", "frontend", "backend", "fullstack", "swe"]],
  ["role-qa", ["qa", "test", "tester", "testing", "review", "reviewer", "verifier", "security", "audit"]],
  ["role-research", ["research", "researcher", "explore", "explorer", "analyst"]],
  ["role-writer", ["writer", "docs", "copy", "editor", "content"]],
  ["role-data", ["data", "analytics", "ml"]],
];

const BUILTIN_TOOLS: Readonly<Record<string, BrandId>> = {
  read: "file",
  notebookread: "file",
  ls: "file",
  edit: "file-edit",
  write: "file-edit",
  multiedit: "file-edit",
  notebookedit: "file-edit",
  grep: "search",
  glob: "search",
  toolsearch: "search",
  webfetch: "web",
  websearch: "web",
  agent: "subagent",
  task: "subagent",
  skill: "skill",
  slashcommand: "skill",
  todowrite: "todo",
  todoread: "todo",
  taskcreate: "todo",
  taskupdate: "todo",
  tasklist: "todo",
  taskget: "todo",
  exitplanmode: "plan",
  enterplanmode: "plan",
  askuserquestion: "ask",
  bashoutput: "terminal",
  killshell: "terminal",
  killbash: "terminal",
  monitor: "terminal",
  listmcpresourcestool: "mcp",
  readmcpresourcetool: "mcp",
};

const MCP_RULES: readonly (readonly [RegExp, BrandId])[] = [
  [/linear/, "linear"],
  [/notion/, "notion"],
  [/figma/, "figma"],
  [/github/, "github"],
  [/gitlab/, "gitlab"],
  [/^git$/, "git"],
  [/slack/, "slack"],
  [/stripe/, "stripe"],
  [/sentry/, "sentry"],
  [/vercel/, "vercel"],
  [/supabase/, "supabase"],
  [/gmail/, "gmail"],
  [/calendar|gcal/, "gcal"],
  [/drive|gdrive/, "gdrive"],
  [/google-?docs|gdocs/, "gdocs"],
  [/sheets|gsheets/, "gsheets"],
  [/jira/, "jira"],
  [/confluence/, "confluence"],
  [/atlassian/, "atlassian"],
  [/postgres|^pg$|neon/, "postgres"],
  [/playwright/, "playwright"],
  [/puppeteer|chrome|browser/, "chrome"],
  [/cloudflare/, "cloudflare"],
  [/firebase/, "firebase"],
  [/asana/, "asana"],
  [/trello/, "trello"],
  [/airtable/, "airtable"],
  [/discord/, "discord"],
  [/posthog/, "posthog"],
  [/dropbox/, "dropbox"],
  [/hugging-?face|^hf$/, "huggingface"],
  [/mongo/, "mongodb"],
  [/redis/, "redis"],
  [/sqlite/, "sqlite"],
  [/docker/, "docker"],
  [/kubernetes|k8s/, "kubernetes"],
  [/^aws|amazon/, "aws"],
  [/gcp|google-cloud|bigquery/, "gcloud"],
  [/claude|anthropic/, "claude"],
  [/openai/, "openai"],
  [/memory/, "memory"],
  [/fetch|brave|exa|tavily|web-?search|firecrawl/, "web"],
  [/filesystem|^fs$/, "file"],
];

const PROGRAM_TABLE: readonly (readonly [BrandId, number, string])[] = [
  ["web", 1, "curl wget http https xh httpie"],
  ["github", 2, "git"],
  ["github", 3, "gh hub"],
  ["gitlab", 3, "glab"],
  ["vercel", 3, "vercel vc"],
  ["supabase", 3, "supabase"],
  ["postgres", 3, "psql pg_dump pg_restore pg_ctl createdb dropdb"],
  ["npm", 2, "npm npx"],
  ["pnpm", 2, "pnpm pnpx"],
  ["yarn", 2, "yarn"],
  ["bun", 2, "bun bunx"],
  ["deno", 2, "deno"],
  ["node", 2, "node tsx ts-node"],
  ["typescript", 3, "tsc typescript"],
  ["vite", 3, "vite"],
  ["vitest", 3, "vitest"],
  ["cypress", 3, "cypress"],
  ["playwright", 3, "playwright"],
  ["expo", 3, "expo eas create-expo-app"],
  ["go", 2, "go gofmt"],
  ["python", 2, "python python3 pip pip3 ipython pipx"],
  ["uv", 2, "uv uvx"],
  ["poetry", 2, "poetry"],
  ["ruff", 3, "ruff"],
  ["pytest", 3, "pytest"],
  ["rust", 2, "cargo rustc rustup"],
  ["swift", 2, "swift swiftc"],
  ["gradle", 2, "gradle gradlew"],
  ["docker", 3, "docker docker-compose podman"],
  ["kubernetes", 3, "kubectl helm k9s kubectx minikube kind"],
  ["terraform", 3, "terraform tofu"],
  ["aws", 3, "aws sam cdk"],
  ["gcloud", 3, "gcloud gsutil bq"],
  ["firebase", 3, "firebase"],
  ["cloudflare", 3, "wrangler cloudflared"],
  ["netlify", 3, "netlify"],
  ["fly", 3, "fly flyctl"],
  ["railway", 3, "railway"],
  ["render", 3, "render"],
  ["stripe", 3, "stripe"],
  ["sentry", 3, "sentry-cli"],
  ["redis", 3, "redis-cli"],
  ["mongodb", 3, "mongosh mongo mongodump"],
  ["sqlite", 3, "sqlite3"],
  ["maestro", 3, "maestro"],
  ["apple", 3, "xcrun xcodebuild xcode-select simctl xcodegen pod"],
  ["claude", 3, "claude"],
  ["openai", 3, "codex openai"],
  ["gemini", 3, "gemini"],
  ["huggingface", 3, "hf huggingface-cli"],
];

const PROGRAMS = new Map<string, { id: BrandId; rank: number }>(
  PROGRAM_TABLE.flatMap(([id, rank, names]) => names.split(" ").map((n) => [n, { id, rank }] as const)),
);

const RUNNERS = new Set(["npx", "pnpx", "bunx", "uvx", "pipx", "npm", "pnpm", "yarn", "bun"]);
const RUNNER_VERBS = new Set(["exec", "dlx", "x", "run"]);
const PREFIX_WORDS = new Set(["do", "then", "else", "elif", "if", "while", "until", "!", "{", "(", "time", "exec", "command", "builtin", "nohup", "caffeinate"]);
const SKIP_PARTS = new Set(["for", "case", "select", "function", "done", "fi", "esac", "}", ")", "cd", "pushd", "popd"]);
const FLAG_WITH_VALUE: Readonly<Record<string, ReadonlySet<string>>> = {
  sudo: new Set(["-u", "-g", "-C", "-h", "-p"]),
  timeout: new Set(["-s", "-k", "--signal", "--kill-after"]),
  nice: new Set(["-n"]),
  env: new Set(["-u", "-C", "-S"]),
  xargs: new Set(["-I", "-n", "-P", "-L", "-d", "-E", "-s"]),
  watch: new Set(["-n", "-d"]),
};

function splitTopLevel(command: string): string[] {
  const parts: string[] = [];
  let quote = "";
  let buf = "";
  for (let i = 0; i < command.length; i++) {
    const c = command[i]!;
    if (quote) {
      if (c === quote) quote = "";
      else if (c === "\\" && quote === '"') buf += command[i++] ?? "";
      buf += c;
      continue;
    }
    if (c === "'" || c === '"') quote = c;
    if (c === ";" || c === "&" || c === "|" || c === "\n") {
      parts.push(buf);
      buf = "";
      continue;
    }
    buf += c;
  }
  parts.push(buf);
  return parts.map((p) => p.trim()).filter(Boolean);
}

function tokenize(part: string): string[] {
  const tokens: string[] = [];
  let quote = "";
  let buf = "";
  let open = false;
  for (const c of part) {
    if (quote) {
      if (c === quote) quote = "";
      else buf += c;
      continue;
    }
    if (c === "'" || c === '"') {
      quote = c;
      open = true;
    } else if (/\s/.test(c)) {
      if (open) tokens.push(buf);
      buf = "";
      open = false;
    } else {
      buf += c;
      open = true;
    }
  }
  if (open) tokens.push(buf);
  return tokens;
}

const isAssignment = (t: string) => /^[A-Za-z_][A-Za-z0-9_]*=/.test(t);
const isDuration = (t: string) => /^\d+(\.\d+)?[smhd]?$/.test(t);
const programName = (t: string) => t.replace(/^[({$]+/, "").split("/").pop()!.toLowerCase();

function packageName(spec: string): string[] {
  const bare = spec.replace(/(.)@.*$/, "$1").toLowerCase();
  if (!bare.startsWith("@")) return [bare];
  const [scope, name = ""] = bare.slice(1).split("/");
  return [name, scope!, name.replace(/^create-/, "")];
}

function skipWithArgs(tokens: string[], i: number, wrapper: string): number {
  const withValue = FLAG_WITH_VALUE[wrapper];
  while (i < tokens.length) {
    const t = tokens[i]!;
    if (t.startsWith("-")) {
      i += withValue?.has(t) ? 2 : 1;
    } else if (isAssignment(t)) {
      i++;
    } else if (wrapper === "timeout" && isDuration(t)) {
      return i + 1;
    } else if (wrapper === "nice" && /^-?\d+$/.test(t)) {
      i++;
    } else {
      return i;
    }
  }
  return i;
}

function commandWords(part: string): string[] {
  const tokens = tokenize(part);
  let i = 0;
  while (i < tokens.length) {
    const t = tokens[i]!;
    const p = programName(t);
    if (isAssignment(t) || PREFIX_WORDS.has(t) || p === "") i++;
    else if (p in FLAG_WITH_VALUE) i = skipWithArgs(tokens, i + 1, p);
    else break;
  }
  return tokens.slice(i);
}

function classifyPart(part: string): { id: BrandId; rank: number } | undefined {
  if (part.startsWith("#")) return undefined;
  const words = commandWords(part);
  const head = words[0];
  if (!head) return undefined;
  const prog = programName(head);
  if (SKIP_PARTS.has(prog)) return undefined;
  const own = PROGRAMS.get(prog);
  if (own?.id === "python") {
    const m = words.indexOf("-m");
    const mod = m >= 0 ? words[m + 1] : undefined;
    const viaModule = mod ? PROGRAMS.get(mod.toLowerCase()) : undefined;
    if (viaModule && viaModule.id !== "python") return viaModule;
  }
  if (RUNNERS.has(prog)) {
    let j = 1;
    while (j < words.length && words[j]!.startsWith("-")) j++;
    if (prog === "pipx" && words[j] === "run") j++;
    const verb = words[j];
    const explicit = verb !== undefined && RUNNER_VERBS.has(verb);
    if (explicit && verb !== "run") j++;
    if (!explicit || verb !== "run") {
      while (j < words.length && words[j]!.startsWith("-")) j++;
      const target = words[j];
      const isRunnerOnly = prog === "npx" || prog === "pnpx" || prog === "bunx" || prog === "uvx" || prog === "pipx";
      if (target && (isRunnerOnly || explicit || prog === "yarn" || prog === "bun")) {
        for (const name of packageName(target)) {
          const hit = PROGRAMS.get(name);
          if (hit && hit.rank >= 2 && !RUNNERS.has(name)) return { id: hit.id, rank: Math.max(hit.rank, own?.rank ?? 0) };
        }
      }
    }
  }
  return own;
}

function stripHeredocs(command: string): string {
  return command
    .replace(/\\\n/g, " ")
    .replace(/<<-?\s*(['"]?)([A-Za-z_]\w*)\1([^\n]*)(?:\n(?:[\s\S]*?\n)?[ \t]*\2[ \t]*(?=\n|$)|\n[\s\S]*$)/g, "$3");
}

function bashLead(command: string): { id: BrandId; words: string[] } {
  let best: { id: BrandId; rank: number; part: string } | undefined;
  let first: string | undefined;
  for (const part of splitTopLevel(stripHeredocs(command))) {
    const words = commandWords(part);
    if (!first && words[0] && !SKIP_PARTS.has(programName(words[0])) && !part.startsWith("#")) first = part;
    const hit = classifyPart(part);
    if (hit && (!best || hit.rank > best.rank)) best = { ...hit, part };
  }
  const lead = best?.part ?? first ?? command;
  return { id: best?.id ?? "terminal", words: commandWords(lead) };
}

function bashBrand(command: string): BrandId {
  return bashLead(command).id;
}

export function bashCommandWords(command: string): string[] {
  return bashLead(command).words;
}

const titleCase = (s: string) =>
  s
    .split(/[-_\s]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(" ");

function mcpIcon(server: string): IconInfo {
  const raw = server.replace(/^(claude[_-]ai|plugin)[_-]+/i, "");
  const key = raw.toLowerCase().replace(/[_\s]+/g, "-");
  const hit = MCP_RULES.find(([re]) => re.test(key));
  if (hit) return brand(hit[1]);
  return brand("plug", titleCase(raw) || "MCP");
}

function toolIcon(name: string, arg: string | undefined): IconInfo {
  if (name.startsWith("mcp__")) return mcpIcon(name.split("__")[1] ?? "");
  const key = name.toLowerCase().replace(/[^a-z]/g, "");
  if (key === "bash" || key === "shell" || key === "exec" || key === "run") {
    return brand(bashBrand(arg ?? ""));
  }
  const builtin = BUILTIN_TOOLS[key];
  if (builtin) return brand(builtin);
  const viaMcp = MCP_RULES.find(([re]) => re.test(name.toLowerCase()));
  return viaMcp ? brand(viaMcp[1]) : brand("tool");
}

function modelBrand(name: string): BrandId | undefined {
  const lower = name.toLowerCase();
  return MODEL_RULES.find(([re]) => re.test(lower))?.[1];
}

function modelIcon(name: string): IconInfo | undefined {
  const id = modelBrand(name);
  return id && brand(id, modelLabel(name));
}

function roleBrand(actor: string): BrandId | undefined {
  const tokens = actor.toLowerCase().split(/[^a-z]+/).filter(Boolean);
  return ROLE_RULES.find(([, words]) => tokens.some((t) => words.includes(t)))?.[0];
}

function agentIcon(s: IconSubject): IconInfo {
  const actor = s.actor?.trim() ?? "";
  const role = actor ? roleBrand(actor) : undefined;
  if (role) return brand(role);
  const fromName = s.name ? modelIcon(s.name) : undefined;
  if (fromName) return fromName;
  if (s.service?.toLowerCase() === "claude-code") return brand("claude-code");
  return brand("agent", actor ? titleCase(actor) : "Agent");
}

const looksLikeTool = (name: string) =>
  name.startsWith("mcp__") || name.toLowerCase().replace(/[^a-z]/g, "") in BUILTIN_TOOLS || /^bash$/i.test(name);

export function iconFor(s: IconSubject): IconInfo {
  const name = s.name?.trim() ?? "";
  switch (s.kind) {
    case "agent":
      return agentIcon(s);
    case "model":
    case "llm":
      return modelIcon(name) ?? brand("model", name ? modelLabel(name) : "Model");
    case "tool":
      return toolIcon(name, s.arg);
    case "io":
      return brand("io");
    default:
      if (looksLikeTool(name)) return toolIcon(name, s.arg);
      return modelIcon(name) ?? agentIcon(s);
  }
}

const WORD_CASE: Readonly<Record<string, string>> = {
  gpt: "GPT",
  oss: "OSS",
  deepseek: "DeepSeek",
  glm: "GLM",
  vl: "VL",
  ai: "AI",
  xai: "xAI",
  moe: "MoE",
  qwq: "QwQ",
};

function wordCase(w: string): string {
  if (WORD_CASE[w]) return WORD_CASE[w]!;
  if (/^(\d+x)?\d+(\.\d+)?[bmkt]$/.test(w)) return w.toUpperCase();
  return w.charAt(0).toUpperCase() + w.slice(1);
}

function mergeNumbers(tokens: string[]): string[] {
  const out: string[] = [];
  for (const t of tokens) {
    const prev = out[out.length - 1];
    if (prev !== undefined && /^\d+(\.\d+)*$/.test(prev) && /^\d{1,2}$/.test(t)) out[out.length - 1] = `${prev}.${t}`;
    else out.push(t);
  }
  return out;
}

function splitGlued(t: string): string[] {
  const m = /^([a-z]{3,})(\d[\d.]*)$/.exec(t);
  return m ? [m[1]!, m[2]!] : [t];
}

export function modelLabel(model: string): string {
  let m = model.trim();
  if (!m) return "";
  m = m.replace(/\[[^\]]*\]$/, "");
  m = m.split("/").pop() ?? m;
  m = m.replace(/^(?:[a-z]{2,4}\.)?(?:anthropic|meta|mistral|amazon|cohere|deepseek|openai|qwen)\./i, "");
  m = m.replace(/-v\d+(?::\d+)?$/i, "").replace(/@.*$/, "").replace(/:/g, "-");
  for (let prev = ""; prev !== m; ) {
    prev = m;
    m = m.replace(/-(?:\d{8}|\d{4}-\d{2}-\d{2}|latest|0\d{2,3}|\d{4})$/i, "");
  }
  const tokens = m.toLowerCase().split(/[-_\s]+/).filter(Boolean);
  const [first = "", ...rest] = tokens;
  if (first === "claude") {
    const family = rest.filter((t) => !/^\d+(\.\d+)?$/.test(t)).map(wordCase).join(" ");
    const version = mergeNumbers(rest.filter((t) => /^\d+(\.\d+)?$/.test(t))).join(" ");
    return [family || "Claude", version].filter(Boolean).join(" ");
  }
  if (first === "gpt" || first === "chatgpt") {
    const [version, ...tail] = rest;
    const head = version ? `GPT-${WORD_CASE[version] ?? (/^\d/.test(version) ? version : version.toUpperCase())}` : "GPT";
    return [first === "chatgpt" ? "ChatGPT" : null, head, ...tail.map(wordCase)].filter(Boolean).join(" ");
  }
  if (/^o\d+$/.test(first)) return [first, ...rest.map(wordCase)].join(" ");
  return mergeNumbers(tokens.flatMap(splitGlued)).map(wordCase).join(" ");
}

const toneStyle = (tone: Tone): { className?: string; style?: CSSProperties } => {
  if (tone === "mono") return {};
  if (tone === "muted") return { className: "text-muted-foreground" };
  if (tone === "actor") return { style: { color: "var(--actor-c, var(--muted-foreground))" } };
  if (typeof tone === "string") return { style: { color: tone } };
  return {
    className: "text-[var(--glyph-light)] dark:text-[var(--glyph-dark)]",
    style: { "--glyph-light": tone[0], "--glyph-dark": tone[1] } as CSSProperties,
  };
};

function GlyphSvg({ id, className, px }: { id: string; className?: string; px?: number }): JSX.Element {
  const b: Brand = BRANDS[id as BrandId] ?? BRANDS.tool;
  const tone = toneStyle(b.tone);
  const cls = cn("size-3.5 shrink-0", tone.className, className);
  const style = px ? { ...tone.style, width: px, height: px } : tone.style;
  const g = b.glyph;
  if ("icon" in g) {
    const Icon = g.icon;
    return <Icon aria-hidden className={cls} style={style} strokeWidth={2} />;
  }
  if ("parts" in g) {
    return (
      <svg aria-hidden viewBox={g.viewBox} className={cls} style={style}>
        {g.parts.map(([fill, d], i) => (
          <path key={i} fill={fill} d={d} />
        ))}
      </svg>
    );
  }
  return (
    <svg aria-hidden viewBox="0 0 24 24" fill="currentColor" className={cls} style={style}>
      <path d={g.d} fillRule={g.evenodd ? "evenodd" : undefined} />
    </svg>
  );
}

export function ProviderGlyph({ id, className }: { id: string; className?: string }): JSX.Element {
  return <GlyphSvg id={id} className={className} />;
}

export function SpanIcon({ subject, className, size = 20 }: { subject: IconSubject; className?: string; size?: number }): JSX.Element {
  const info = iconFor(subject);
  return (
    <span
      title={info.label}
      className={cn(
        "inline-flex shrink-0 items-center justify-center rounded-[5px] border border-border bg-muted text-foreground",
        className,
      )}
      style={{ width: size, height: size }}
    >
      <GlyphSvg id={info.id} px={Math.round(size * 0.62)} />
    </span>
  );
}
