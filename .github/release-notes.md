Download the `.dmg`, open it and drag asx to Applications. Requires macOS 12 or later.

The app is not notarized by Apple, so macOS blocks the first launch: open asx once, close the warning, then choose **Open Anyway** under **System Settings > Privacy & Security**.

The build runs on Apple silicon and Intel; it has not been tested on an Intel Mac. To check the download, put both files in one folder and run `shasum -a 256 -c asx-*.dmg.sha256`.

On Windows, extract the Windows ZIP to a folder and open `asx-app.exe`. The companion `asx.exe` is included. Windows requires WebView2 Runtime. Verify the ZIP using its accompanying SHA-256 file.
