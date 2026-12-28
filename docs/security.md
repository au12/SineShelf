# Security

- **One password for the whole shelf.** Everyone who has it can listen, label and file. There are no separate accounts.
- **No password** is possible on a home network. Then SineShelf turns away any visitor a proxy passes on from a public address.
- **Two-step sign-in** is under **Settings > Password**. Signing in then also takes a code from an authenticator app. Each code works once.
- **Guessing is slow.** After five wrong tries a visitor waits, longer each time, up to 15 minutes. Wrong codes are limited for everyone together.
- **Changing the password** signs every other device out.

## Behind Nginx Proxy Manager

Forward to `http://your-server:7463`, with SSL on. WebSockets aren't needed. For adding large recordings from outside, put this in the proxy host's Advanced tab:

```
client_max_body_size 0;
```

## Lost your phone or password?

Stop the container and open `settings.json` in `/data`. To turn two-step sign-in off, remove the `TwoStep` line. To choose a new password, set `"Pass": null`. Mind the commas, then start it again.

## Inside

The container starts as root only to make `/data` writable, then runs as `PUID:PGID`. It can only reach files inside the recordings folder and doesn't follow links that lead out of it. The page loads nothing from other sites.

Found a hole? Please use [GitHub's private report](https://github.com/au12/SineShelf/security/advisories/new) rather than an issue.
