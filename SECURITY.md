# Security

asx reads coding-agent sessions, which often contain source code, file paths and credentials, so security reports are welcome.

## Reporting

Please report a vulnerability privately through GitHub: on this repository's **Security** tab, choose **Report a vulnerability**. Do not open a public issue for it. Include the asx release or commit you used, what you did, and what happened.

This is a personal project maintained in spare time: expect an acknowledgement within a week and a fix as soon as is practical. Only the latest release and the latest commit on `main` are supported.

## In scope

- Remote queries: a device outside your own Tailscale account reading data, or any write, capture or settings change over the network.
- Writes to agent files or settings, or running an agent program.
- Network use other than remote queries you turned on.
- Credentials surviving redaction in `asx read` or search snippets.
- The desktop app opening, revealing or saving files outside what the user chose.

Redaction matches known credential shapes, so it can miss some; a missed format is still worth reporting.
