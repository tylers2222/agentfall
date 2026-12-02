# Third-party notices

## Agent Trace component (21st.dev)

`web/src/components/ui/agent-trace.tsx` started from the "Agent Trace" component published on
21st.dev by the user `n1m4mz`:

- Page: https://21st.dev/@n1m4mz/components/agent-trace
- Registry entry it was installed from: https://21st.dev/r/n1m4mz/agent-trace.json

It has since been changed substantially: actor pills and colors, agent steps inside bars, the
parallelism summary and sparkline, a resizable name column, a status badge, and more.

The component page lists the license as MIT and the author as NIMA MZ (https://21st.dev/@n1m4mz).
The page gives no copyright line, so the notice below names the author as listed.

```
MIT License

Copyright (c) 2026 NIMA MZ (https://21st.dev/@n1m4mz)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## npm and Go dependencies

The web UI's npm dependencies (React, Tailwind CSS, lucide-react, shadcn/ui helpers and others)
and the Go module dependencies (modernc.org/sqlite, OpenTelemetry protobuf definitions and
others) keep their own licenses. Those are listed in `web/package-lock.json` and `go.sum`. The
built UI in `web/dist` bundles the npm dependencies.
