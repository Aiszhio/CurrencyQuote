#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

export PATH="$PWD/.tools/bin:$PATH"
mkdir -p .tools/bin pkg api/openapi

GOBIN="$PWD/.tools/bin" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6
GOBIN="$PWD/.tools/bin" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
GOBIN="$PWD/.tools/bin" go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@v2.26.3
GOBIN="$PWD/.tools/bin" go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2@v2.26.3

protoc --experimental_allow_proto3_optional -I api -I third_party \
  --go_out=pkg --go_opt=paths=source_relative \
  --go_opt=Mgoogle/protobuf/timestamp.proto=google.golang.org/protobuf/types/known/timestamppb \
  --go-grpc_out=pkg --go-grpc_opt=paths=source_relative \
  --grpc-gateway_out=pkg --grpc-gateway_opt=paths=source_relative \
  --openapiv2_out=api/openapi \
  --openapiv2_opt=allow_merge=true,merge_file_name=quotes \
  --openapiv2_opt=disable_default_responses=true,json_names_for_fields=false \
  --openapiv2_opt=openapi_configuration=api/openapi/quotes.config.yaml \
  quotes/v1/quotes.proto
