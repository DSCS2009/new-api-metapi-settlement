# Local route settlement build

Modified 2026-12-19 from New API v1.0.0-rc.53. This distribution is under the GNU AGPL v3. The original notices remain in LICENSE, NOTICE and the source files.

The changes in main.go, relay/channel/api_request.go, relay/relay_task.go and service add per-request upstream cost receipts, a private Unix socket and settlement using the standard billing session. The usage log marks cost and estimate sources. The dashboard footer provides this archive. No database schema changes are required.

With Go 1.27.5 and Bun 1.4.4 on PATH, create an empty .tools folder and run bash build-route-release.sh. The executable is .tools/friends-api. Set METAPI_COST_HOST to the internal host and port of the metering service, and METAPI_COST_SOCKET to a private Unix socket path shared with that service. If unset, the original billing behavior applies. The companion metapi-receipts.mjs is loaded in the matching Metapi process via NODE_OPTIONS=--import=/path/to/metapi-receipts.mjs with the same socket path and METAPI_COST_KEY_ID set to the allowed downstream key ID. The parent socket directory needs the setgid bit and a group accessible to Metapi.
