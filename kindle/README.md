# Kindle client

This optional client assumes a compatible Paperwhite with shell access and FBInk already installed. No firmware, binaries or modification tools are distributed. Use the browser preview for a hardware-free demo.

1. Copy skywindow.sh, refresh.sh and skywindow.conf.example into the same client directory. Rename the example to skywindow.conf on the reader.
2. Set SERVER_URL to the server's /display.png endpoint on your trusted LAN. The sample address is reserved for documentation. The shell sources this configuration, so use only a file you control.
3. Run `sh skywindow.sh --once` to check a single frame. Run `sh skywindow.sh` for the polling loop. Use `sh refresh.sh` to request a full refresh.

With curl, the reader reports status and uses conditional downloads. The wget fallback compares downloaded bytes locally. A periodic full refresh clears ghosting. The client keeps runtime files in temporary storage and retries after connection failures.

The offline fixture `sh kindle/test-refresh.sh` runs on a POSIX host with mocked device commands. It exercises refresh behavior without a reader.
