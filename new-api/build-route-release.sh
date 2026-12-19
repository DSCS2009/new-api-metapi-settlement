#!/usr/bin/env bash
set -euo pipefail
export CGO_ENABLED=0
gofmt -w main.go relay/channel/api_request.go service/text_quota.go service/quota.go service/task_billing.go relay/relay_task.go service/route_cost*.go
export PATH="$PWD/.tools:$PATH"
printf '%s\n' v1.0.0-rc.53 > VERSION
(cd web; bun install --frozen-lockfile --ignore-scripts && DISABLE_ESLINT_PLUGIN=true VITE_REACT_APP_VERSION=v1.0.0-rc.53 bun --bun run build) >.tools/build-ui.log 2>&1
go test -p 8 -run 'TestRouteCosts|TestBillingSession|TestPostTextConsumeQuota|TestPostAudioConsumeQuota' ./service
tar --owner=0 --group=0 --numeric-owner --exclude=./web/node_modules --exclude=./web/dist --exclude=./.tools --exclude=./pricing-reference.json --exclude=./.git --exclude=./.env -czf .tools/new-api-source.tar.gz .
cp .tools/new-api-source.tar.gz web/dist/
go build -trimpath -ldflags="-s -w -X github.com/QuantumNous/new-api/common.Version=v1.0.0-rc.53" -o .tools/friends-api .
