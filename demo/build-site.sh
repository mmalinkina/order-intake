set -eu

output=${1:?provide the output directory}
mkdir -p "$output"
cp demo/site/* demo/purchase-order.pdf "$output/"
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$output/"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$output/order-intake.wasm" ./cmd/order-intake-demo
