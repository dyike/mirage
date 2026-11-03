Generated helper binaries live here. Run python3 scripts/build-session-agent.py
before building clients. Android build scripts do this automatically.
Supported: Linux/macOS, amd64/arm64. No credentials or host state are embedded.

The helper is launched over SSH, installs under ~/.mirage/bin, and uses private
Unix sockets under ~/.mirage/sessions-v1. No TCP/UDP listener or root service.
The current preview retains 500 scrollback lines and expires sessions after
24 hours detached. Reattaching transfers control to the new client. A host
reboot, account logout policy that kills user processes, or explicit session
termination ends the process; this is not a checkpoint/restore system.

Run go test -race ./internal/sessionagent ./internal/sessionwire ./internal/ssh
./internal/session and go test ./internal/ui after generating the helpers.
The macOS SSH integration test uploads and runs the actual bundled executable
in an isolated test HOME. Generated binaries are intentionally not checked in.
