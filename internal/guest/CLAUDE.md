# internal/guest

Runs commands inside a guest over an open SSH connection. [`docs/architecture/runnyd.md`](../../docs/architecture/runnyd.md#windows-guests) describes how a Windows guest starts the runner.

- **Files are split by guest OS.** `guest_posix.go` covers macOS and Linux guests, `winguest.go` covers Windows guests, and `guest.go` contains the shared code and chooses between them. Don't rename `winguest.go` to `guest_windows.go`: Go would then compile it only on Windows hosts, and macOS and Linux CI would stop testing it.
- **Handle Windows before calling `perOS`.** `perOS` chooses between the macOS and Linux scripts and returns an error for any other OS, including Windows.
- **Send Windows commands through `encodedCommand`, and files through `scpSource` and `scpSinkCommand`.** A command passes through SSH, `cmd.exe`, and PowerShell, which break quotes and newlines. Sending file data to PowerShell's standard input hangs or drops the connection.
- **To read a file that the guest is still writing, open it with `ReadWrite` sharing and copy it to `[Console]::OpenStandardOutput()`.** `Get-Content` and `ReadAllBytes` fail while another process has the file open for writing. The script still exits with 0, and its output contains the error text.
- **Check the encoding of any file that PowerShell 5.1 wrote.** PowerShell 5.1 writes UTF-16 by default, so a UTF-8 search for text such as `Listening for Jobs` never matches.
- **Change `administrators_authorized_keys` only through `psAppendAuthorizedKeyLine`.** Windows OpenSSH silently ignores the file if its permissions are wrong.
