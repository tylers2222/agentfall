import { iconFor, modelLabel, type IconSubject } from "./span-icons";

let failures = 0;
let total = 0;

function expect(subject: IconSubject, id: string, label?: string) {
  total++;
  const got = iconFor(subject);
  const ok = got.id === id && (label === undefined || got.label === label);
  if (!ok) failures++;
  console.assert(ok, `iconFor(${JSON.stringify(subject)}) = ${JSON.stringify(got)}, want ${id}${label ? ` / ${label}` : ""}`);
}

function expectLabel(model: string, want: string) {
  total++;
  const got = modelLabel(model);
  if (got !== want) failures++;
  console.assert(got === want, `modelLabel(${JSON.stringify(model)}) = ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
}

const bash = (arg: string, id: string, label?: string) => expect({ kind: "tool", name: "Bash", arg }, id, label);
const mcp = (name: string, id: string, label?: string) => expect({ kind: "tool", name, arg: "" }, id, label);
const model = (name: string, id: string, label?: string) => expect({ kind: "model", name }, id, label);

expectLabel("claude-opus-5-5", "Opus 5.5");
expectLabel("claude-fable-5-2", "Fable 5.2");
expectLabel("claude-sonnet-5-5", "Sonnet 5.5");
expectLabel("claude-haiku-4-5-20251001", "Haiku 4.5");
expectLabel("claude-3-5-sonnet-20241022", "Sonnet 3.5");
expectLabel("claude-opus-4-1@20250805", "Opus 4.1");
expectLabel("us.anthropic.claude-sonnet-4-5-20250929-v1:0", "Sonnet 4.5");
expectLabel("claude-opus-5-5[1m]", "Opus 5.5");
expectLabel("gpt-6-sol", "GPT-6 Sol");
expectLabel("gpt-4o-mini", "GPT-4o Mini");
expectLabel("gpt-3.5-turbo-0613", "GPT-3.5 Turbo");
expectLabel("gpt-oss-120b", "GPT-OSS 120B");
expectLabel("o3-mini", "o3 Mini");
expectLabel("gemini-2.5-pro", "Gemini 2.5 Pro");
expectLabel("meta-llama/Llama-3.3-70B-Instruct", "Llama 3.3 70B Instruct");
expectLabel("llama3.1:8b", "Llama 3.1 8B");
expectLabel("mistral-large-latest", "Mistral Large");
expectLabel("deepseek-r1", "DeepSeek R1");
expectLabel("grok-4-fast", "Grok 4 Fast");
expectLabel("qwen2.5-coder-32b", "Qwen 2.5 Coder 32B");
expectLabel("my-house-model", "My House Model");

model("claude-opus-5-5", "claude", "Opus 5.5");
model("claude-fable-5-2", "claude", "Fable 5.2");
expect({ kind: "llm", name: "claude-sonnet-5-5" }, "claude", "Sonnet 5.5");
model("gpt-6-sol", "openai", "GPT-6 Sol");
model("o1", "openai");
model("o3-mini", "openai");
model("o5", "openai");
model("openai/gpt-4.1", "openai");
model("gemini-2.5-flash", "gemini");
model("gemma-3-27b", "gemini");
model("llama-3.1-405b", "meta");
model("mixtral-8x7b", "mistral");
model("codestral-latest", "mistral");
model("deepseek-chat", "deepseek");
model("grok-4", "xai");
model("qwen3-max", "qwen");
model("sonar-pro", "perplexity");
model("unknown-thing", "model", "Unknown Thing");
expect({ kind: "model" }, "model", "Model");

const builtins: [string, string, string][] = [
  ["Read", "file", "File"],
  ["Edit", "file-edit", "Edit"],
  ["Write", "file-edit", "Edit"],
  ["MultiEdit", "file-edit", "Edit"],
  ["NotebookEdit", "file-edit", "Edit"],
  ["Grep", "search", "Search"],
  ["Glob", "search", "Search"],
  ["ToolSearch", "search", "Search"],
  ["WebFetch", "web", "Web"],
  ["WebSearch", "web", "Web"],
  ["Agent", "subagent", "Agent"],
  ["Task", "subagent", "Agent"],
  ["Skill", "skill", "Skill"],
  ["TodoWrite", "todo", "Todos"],
  ["AskUserQuestion", "ask", "Question"],
  ["ExitPlanMode", "plan", "Plan"],
  ["SomethingNew", "tool", "Tool"],
];
for (const [name, id, label] of builtins) expect({ kind: "tool", name }, id, label);

mcp("mcp__linear__save_issue", "linear", "Linear");
mcp("mcp__linear-work__list_issues", "linear", "Linear");
mcp("mcp__notion__notion-search", "notion", "Notion");
mcp("mcp__figma__get_design_context", "figma", "Figma");
mcp("mcp__github__create_pull_request", "github", "GitHub");
mcp("mcp__slack__post_message", "slack", "Slack");
mcp("mcp__stripe__list_customers", "stripe", "Stripe");
mcp("mcp__sentry__get_issue", "sentry", "Sentry");
mcp("mcp__vercel__deploy", "vercel", "Vercel");
mcp("mcp__supabase__execute_sql", "supabase", "Supabase");
mcp("mcp__claude_ai_Google_Drive__search", "gdrive", "Google Drive");
mcp("mcp__claude_ai_Gmail__send", "gmail", "Gmail");
mcp("mcp__claude_ai_Google_Calendar__list_events", "gcal", "Google Calendar");
mcp("mcp__atlassian__getJiraIssue", "atlassian", "Atlassian");
mcp("mcp__jira__search", "jira", "Jira");
mcp("mcp__confluence__get_page", "confluence", "Confluence");
mcp("mcp__postgres__query", "postgres", "Postgres");
mcp("mcp__playwright__browser_navigate", "playwright", "Playwright");
mcp("mcp__claude-in-chrome__navigate", "chrome", "Browser");
mcp("mcp__doop__get_frame_screenshot", "plug", "Doop");
mcp("mcp__doop__edit_frame_html", "plug", "Doop");
mcp("mcp__t3-code__create_issue", "plug", "T3 Code");
mcp("mcp__excalidraw__create_view", "plug", "Excalidraw");

bash("cat web/src/App.tsx", "terminal", "Terminal");
bash("ls -la", "terminal");
bash("sed -n 1,80p x.go", "terminal");
bash("grep -rn foo .", "terminal");
bash("wc -l *.ts", "terminal");
bash("git status", "github", "GitHub");
bash("gh pr view 12", "github", "GitHub");
bash("cd ../..; git status", "github");
bash("git fetch -q; git checkout -b x", "github");
bash('A="--as eng" ; vercel board read x', "vercel", "Vercel");
bash('A="--as ops" vercel board read …', "vercel");
bash("vercel board read …", "vercel");
bash("supabase db reset", "supabase", "Supabase");
bash("psql $DATABASE_URL -c 'select 1'", "postgres", "Postgres");
bash("npm run build", "npm", "npm");
bash("npx tsc -b --noEmit", "typescript", "TypeScript");
bash("npx expo start", "expo", "Expo");
bash("timeout 60 npx expo export", "expo", "Expo");
bash("npx -y playwright test", "playwright", "Playwright");
bash("npx @playwright/test --version", "playwright");
bash("node scripts/x.mjs", "node", "Node.js");
bash("npx some-random-pkg", "npm");
bash("pnpm dlx vercel@latest deploy", "vercel");
bash("go test ./...", "go", "Go");
bash("cd internal && go vet ./...", "go");
bash("python3 -c 'print(1)'", "python", "Python");
bash("python3 -m pytest -q", "pytest", "pytest");
bash("pip install -r requirements.txt", "python");
bash("docker compose up -d", "docker", "Docker");
bash("kubectl get pods -n prod", "kubernetes", "Kubernetes");
bash("aws s3 ls", "aws", "AWS");
bash("gcloud run deploy api", "gcloud", "Google Cloud");
bash("curl -s https://example.com", "web", "Web");
bash("stripe listen --forward-to localhost:3000", "stripe", "Stripe");
bash("maestro test flows/login.yaml", "maestro", "Maestro");
bash("xcrun simctl boot 'iPhone 17'", "apple", "Xcode");
bash("xcodebuild -scheme App build", "apple", "Xcode");
bash("for f in *; do cat $f; done", "terminal");
bash("for f in *.go; do go vet $f; done", "go");
bash("sudo docker ps", "docker");
bash("sudo -u postgres psql", "postgres");
bash("FOO=1 BAR=2 go run .", "go");
bash("env GOOS=linux go build", "go");
bash("echo hi && git push origin HEAD", "github");
bash("curl -s x | python3 -m json.tool", "python");
bash("git log --oneline | head -5; gh pr create", "github");
bash("cat <<'EOF' > notes.txt\ngo to the store and docker it\nEOF\nwc -l notes.txt", "terminal");
bash("cat <<'EOF' | python3\nprint(1)\nEOF", "python");
bash("echo 'git; vercel' > x", "terminal");
bash("", "terminal");

expect({ kind: "agent", actor: "ops" }, "role-ops", "Ops");
expect({ kind: "agent", actor: "product" }, "role-product", "Product");
expect({ kind: "agent", actor: "design" }, "role-design", "Design");
expect({ kind: "agent", actor: "eng" }, "role-eng", "Engineering");
expect({ kind: "agent", actor: "qa" }, "role-qa", "QA");
expect({ kind: "agent", actor: "orchestrator" }, "role-orchestrator", "Orchestrator");
expect({ kind: "agent", actor: "Eng-2" }, "role-eng");
expect({ kind: "agent", actor: "wizard" }, "agent", "Wizard");
expect({ kind: "agent" }, "agent", "Agent");
expect({ kind: "agent", name: "claude-opus-5-5" }, "claude", "Opus 5.5");
expect({ kind: "agent", service: "claude-code" }, "claude-code", "Claude Code");
expect({ kind: "io" }, "io", "I/O");

expect({ name: "mcp__linear__save_issue" }, "linear");
expect({ name: "Bash", arg: "gh pr view 12" }, "github");
expect({ name: "claude-fable-5-2" }, "claude", "Fable 5.2");
expect({ actor: "design" }, "role-design");

if (failures) throw new Error(`span-icons: ${failures}/${total} checks failed`);
console.log(`span-icons: ${total} checks passed`);
