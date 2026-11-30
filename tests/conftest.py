import pytest


@pytest.fixture(autouse=True)
def _disable_langsmith_upload_in_tests(monkeypatch: pytest.MonkeyPatch) -> None:
    """Prevent tests from flushing dummy LangSmith spans to api.smith.langchain.com."""
    monkeypatch.setenv("LANGSMITH_TRACING", "false")
    monkeypatch.setenv("LANGCHAIN_TRACING_V2", "false")
