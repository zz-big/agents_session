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
| `frontend/src/features/reader/conversation/MessageContent.tsx` | `github.com/assistant-ui/assistant-ui/packages/ui/src/components/react/assistant-ui/elements/markdown-text.tsx` (Markdown component overrides and code header, adapted to react-markdown) | `38e653bf2c42793e04467171156b2610c11efc0e` | Copyright (c) 2026 AgentbaseAI Inc., MIT |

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

The official macOS app icons of the providers are bundled locally for identification only. Each is the 64×64 (`icon_32x32@2x`) rendition taken from the app's icon file with `iconutil`, without other changes; Claude's icon file has no 64×64 rendition, so its 128×128 rendition is scaled down with `sips`:

- `frontend/src/components/ui/assets/codex.png`: OpenAI Codex desktop app 26.1209.41427 (`ChatGPT.app`, `com.openai.codex`), `Contents/Resources/electron.icns`
- `frontend/src/components/ui/assets/claude.png`: Anthropic Claude desktop app 19.9903.1 (`com.anthropic.claudefordesktop`), `Contents/Resources/electron.icns`
- `frontend/src/components/ui/assets/opencode.png`: OpenCode desktop app 2.4.3 (`ai.opencode.desktop`), `Contents/Resources/icon.icns`
- `frontend/src/components/ui/assets/grokbuild.png`: Grok Build desktop app 3.34.14 (bundled as `Cursor.app`, `com.todesktop.230313mzl4w4u92`), `Contents/Resources/Cursor.icns`
- `frontend/src/components/ui/assets/kimi.png`: Kimi desktop app 3.2.31 (`com.moonshot.kimichat`), `Contents/Resources/icon.icns`
- `frontend/src/components/ui/assets/deepseek.png`: DeepSeek Harness desktop app 0.3.0-rc.1 (`com.deepseek.dsh`), `Contents/Resources/icon.icns`

These are provider brand assets, not MIT-licensed application components. All rights in these marks remain with their respective owners. No remote asset is loaded at runtime.

Desktop package versions and dependency licenses are recorded in `frontend/package-lock.json`. Markdown is rendered with the pinned react-markdown, remark-gfm and rehype-highlight packages. The adapted component overrides and code header are listed above; no other assistant-ui, AI Elements or shadcn/ui source is bundled.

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
