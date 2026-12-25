# Unlicense

Unlicense is an optional application for the Ervisio installation. Configure its worker separately. Proxy both the public Git host and `unlicense.ervisio.app` to the ErvisioRepo HTTP listener preserving Host. Use HTTPS on both. Never expose the Python listener.

1. Give the worker and ErvisioRepo the same random `UNLICENSE_PROXY_SECRET` of at least 32 characters through a protected environment file.
2. Set `UNLICENSE_UPSTREAM=http://127.0.0.1:8758` on ErvisioRepo when the containers share a network namespace. A separate private backend must use TLS. If unset, the tool host redirects to `https://ervisio.app/`.
3. Configure the instance master key to enable encrypted storage of provider and Claude keys. Back it up separately. Each key is bound to the account and purpose.
4. In Admin → Users → Access, grant Unlicense to individual accounts. Every account starts disabled, including admins. Revocation deletes grants. The next request requires a live parent session and permission.

The Git host keeps its original host-only cookie. A browser proof and a single-use code valid for 45 seconds link a second host-only cookie to the session. A denied visit redirects without an error page. Do not log request headers, query strings or bodies on these routes.

Repository reads and commits run as the signed-in user. New repositories are private. Editing a branch requires push permission and a matching parent commit. Excluded files are not implicit deletions. A failed initial commit may leave an empty private repository. Publishing accepts at most 20,000 changes, 256 MiB of changed data and 512 MiB of request data, subject to normal per-file limits, hooks and quota. The regular web editor retains its usual limits.
