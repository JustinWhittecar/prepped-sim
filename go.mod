module github.com/JustinWhittecar/prepped-sim

go 1.27.0

require (
	github.com/wowsims/forever v1.0.118
	google.golang.org/protobuf v1.36.12
)

replace github.com/wowsims/forever => ../src/forever
