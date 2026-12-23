# Python with uv Example

[uv](https://docs.astral.sh/uv/) manages your Python dependencies and virtual environment. This example installs the locked dependencies with `uv sync` in the `init_hook`.

## How to Run

In this directory, run:

`devbox run run_test`

## Configuration

To use uv in your own project, run `devbox add python uv`.

Devbox's Python plugin creates a virtual environment in `$VENV_DIR` (`.venv` in your project by default) and sets `UV_PROJECT_ENVIRONMENT` to the same path. Commands like `uv sync`, `uv add` and `uv run` therefore use the environment that Devbox created, with the Python version from your `devbox.json`.

To run `python` without `uv run`, activate the environment with `. "$VENV_DIR/bin/activate"`, or add that command to your `init_hook`.

If your project needs a Python version that isn't in your `devbox.json`, uv downloads its own Python. This example sets `UV_PYTHON_DOWNLOADS` to `never`, so uv shows an error instead. To fix the error, add the version that your project needs, for example with `devbox add python@3.13`.
