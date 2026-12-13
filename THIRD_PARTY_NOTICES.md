# Third-Party Notices

Code ported from other projects. One entry per ported file, added in the same change that ports it.

| Our file | Upstream file | Upstream commit | License |
|---|---|---|---|
| `internal/fswatch/native_darwin.go` | `github.com/wesm/agentsview/internal/fsevents/fsevents_darwin.go` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `internal/fswatch/bridge_darwin.c` | `github.com/wesm/agentsview/internal/fsevents/bridge_darwin.c` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `internal/fswatch/bridge_darwin.h` | `github.com/wesm/agentsview/internal/fsevents/bridge_darwin.h` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `internal/provider/claudecode/record.go` | `github.com/wesm/agentsview/internal/parser/claude.go` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `internal/provider/claudecode/blocks.go` | `github.com/wesm/agentsview/internal/parser/claude.go` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `internal/provider/claudecode/input.go` | `github.com/wesm/agentsview/internal/parser/claude.go` | `b133a6fce3d2c1f12fcc3144df61efdff6d16e70` | Copyright (c) 2026 Kenn Software LLC, MIT |
| `frontend/src/features/sessions/MessageContent.tsx` | `github.com/assistant-ui/assistant-ui/packages/ui/src/components/react/assistant-ui/elements/markdown-text.tsx` (Markdown composition and code header, adapted) | `38e653bf2c42793e04467171156b2610c11efc0e` | Copyright (c) 2026 AgentbaseAI Inc., MIT |

## agentsview

MIT License

Copyright (c) 2026 Kenn Software LLC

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

## Desktop provider marks

The unmodified provider marks are bundled locally for identification only:

- `frontend/src/components/ui/assets/openai.svg`: OpenAI, https://openai.com/favicon.svg
- `frontend/src/components/ui/assets/claude.svg`: Anthropic, https://claude.com/icon.svg
- `frontend/src/components/ui/assets/opencode.svg`: OpenCode, `out/renderer/favicon.svg` in the official OpenCode desktop app 2.4.3 (`ai.opencode.desktop`)

These are provider brand assets, not MIT-licensed application components. All rights in these marks remain with their respective owners. No remote asset is loaded at runtime.

Desktop package versions and dependency licenses are recorded in `frontend/package-lock.json`. Message rendering uses the pinned assistant-ui React/core/Markdown packages and Radix primitives. The adapted Markdown composition/code header is listed above; no AI Elements or shadcn/ui source is bundled.

## assistant-ui

MIT License

Copyright (c) 2026 AgentbaseAI Inc.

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
