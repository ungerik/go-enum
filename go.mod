module unger.software/go-enum

go 1.26.0

require (
	github.com/stretchr/testify v1.12.1
	golang.org/x/tools v0.53.0
)

require (
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
)

// Moved to unger.software/go-enum; up to v1.3.0 the module path was github.com/ungerik/go-enum.
retract [v1.0.0, v1.3.0]
