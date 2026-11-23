#!/bin/sh
set -eu

cd "$(dirname "$0")/../.."
protoc --go-grpc_out="require_unimplemented_servers=false:." --go_out="." proto/beacon.proto
cp proto/beacon.proto proto/beacon.pb.go proto/beacon_grpc.pb.go agent/proto/
