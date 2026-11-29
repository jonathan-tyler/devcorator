mod devcontainer

# Inside the development environment: focused setup and capability-check tests.
test:
    go test -count=1 ./tests/agent-profile/...

# Inside the authoring environment: seed only missing synthetic profile resources.
overlay-profile-setup $selected="/home/nonroot/.config/devcorator":
    bash examples/profiles/agent/setup.sh "$selected"

# Inside the development environment: build the native CLI and portable target checker.
build:
    mkdir -p tests/output
    go build -o tests/output/devcorator ./cmd/devcorator
    CGO_ENABLED=0 go build -o tests/output/agent-capabilities ./tests/agent-profile/capabilities

# Inside the disposable target: run a previously built checker without Go or just dependencies.
capabilities $binary $check="all":
    "$binary" -check "$check"
