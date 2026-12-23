# Contributing

Run `make setup`, `make test`, `make lint`, and the browser suite before proposing a change. Keep operation and serialization changes versioned. The environment fingerprint also includes the operation source, so changes invalidate affected artifacts conservatively.

Add operations only through the registry. Validate input bounds, determinism, output schema, train/test isolation and resource use. Do not add arbitrary code execution, pickle loading, or URL fetches to the worker API.

Policy changes need byte-budget, tie-breaking, causal prediction, and trace parity tests. Report adaptations clearly. Preserve raw trial files and provenance for any performance claim; publish negative findings. Do not edit measured results by hand.

Keep commits concise. Describe test commands and remaining limitations in pull requests. Never commit secrets, generated datasets, virtual environments, or local runtime state.
