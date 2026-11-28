# Host only: launch a named environment with an explicitly selected data directory.
authoring $selected $override="":
    bash .devcontainer/host/profile.sh up authoring "$selected" "$override"

# Host only: selected configuration is mounted read-only.
verification $selected $override="":
    bash .devcontainer/host/profile.sh up verification "$selected" "$override"

# Host only: enter the exact saved named-environment ID.
enter $mode $container:
    bash .devcontainer/host/profile.sh enter "$mode" "$container"

# Inside verification: native CLI -> engine -> disposable target -> capability checks.
overlay-profile-check $proof $binary:
    AGENT_CONFIG_ROOT=/home/nonroot/.config/devcorator AGENT_PROOF_DIR="$proof" OVERLAY_PROFILE_BINARY="$binary" bash tests/agent-profile/exercise.sh
