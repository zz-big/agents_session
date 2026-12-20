The quickest way to install or update is the one-line command in the README: it picks the right file below, checks its SHA-256 and installs it. To install by hand, use the file for your platform; each has a `.sha256` next to it.

**macOS 12 or later** (Apple silicon and Intel; not yet tested on an Intel Mac): open the `.dmg` and drag asx to Applications. The app is not notarized by Apple, so macOS blocks the first launch of a downloaded copy: close the warning, then choose **Open Anyway** under **System Settings > Privacy & Security**. A copy installed with the one-line command opens without this step. Check the download with `shasum -a 256 -c asx-*.dmg.sha256`.

**Windows 10/11 (x64)**: extract the ZIP to a folder and open `asx-app.exe`; keep `asx.exe` next to it. Requires the Microsoft Edge WebView2 Runtime. The app is not signed, so SmartScreen may warn: choose **More info > Run anyway**.

**Linux (amd64, arm64)**: command line only. Extract the archive, put `asx` in `~/.local/bin`, copy `SKILL.md` to `~/.agents/skills/asx/`, and link `~/.claude/skills/asx` to that folder if you use Claude Code. Then run `asx projects add <folder>` and `asx capture --watch`.
