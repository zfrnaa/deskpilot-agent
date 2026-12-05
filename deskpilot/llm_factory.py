"""Shared LLM factory and quota-check helpers for DeskPilot agents."""

from __future__ import annotations

import os
from typing import Any


def _suppress_afc_warning() -> None:
    """Suppress noisy google.genai AFC warning emitted by langchain-google-genai generate_content calls."""
    try:
        from google.genai import models

        models.Models._logged_afc_warning = True
    except Exception:
        pass


def get_ollama_vision_llm(
    ollama_model: str = "minicpm-v",
    ollama_url: str = "http://localhost:11434",
) -> Any:
    """Instantiate and return Ollama Chat model for vision classification."""
    try:
        from langchain_ollama import ChatOllama

        return ChatOllama(
            model=ollama_model or "minicpm-v",
            base_url=ollama_url or "http://localhost:11434",
            temperature=0.1,
        )
    except ImportError:
        try:
            from langchain_community.chat_models import ChatOllama

            return ChatOllama(
                model=ollama_model or "minicpm-v",
                base_url=ollama_url or "http://localhost:11434",
                temperature=0.1,
            )
        except Exception:
            return None


def get_ollama_reasoning_llm(
    ollama_model: str = "qwen2.5:3b",
    ollama_url: str = "http://localhost:11434",
    temperature: float = 0.1,
) -> Any:
    """Instantiate and return Ollama Chat model for reasoning / tool calling."""
    try:
        from langchain_ollama import ChatOllama

        return ChatOllama(
            model=ollama_model or "qwen2.5:3b",
            base_url=ollama_url or "http://localhost:11434",
            temperature=temperature,
        )
    except ImportError:
        try:
            from langchain_community.chat_models import ChatOllama

            return ChatOllama(
                model=ollama_model or "qwen2.5:3b",
                base_url=ollama_url or "http://localhost:11434",
                temperature=temperature,
            )
        except Exception:
            return None


def check_gemini_quota(
    gemini_api_key: str | None = None,
    model: str = "gemini-3.8-flash",
) -> bool:
    """Pre-flight check whether Gemini API key is valid and has available quota/credits.

    Sends a lightweight invocation ("ping") with a strict timeout.
    Returns True if response received successfully, False if quota/credits exhausted,
    rate-limited, model unavailable, or key missing/invalid.
    """
    key = gemini_api_key or os.getenv("GEMINI_API_KEY", "")
    if not key:
        return False

    try:
        _suppress_afc_warning()
        from langchain_google_genai import ChatGoogleGenerativeAI

        probe_llm = ChatGoogleGenerativeAI(
            model=model,
            google_api_key=key,
            temperature=0.0,
            timeout=8,
            max_retries=1,
        )
        # Perform minimal probe
        probe_llm.invoke("ping")
        return True
    except Exception as e:
        err_msg = str(e).lower()
        quota_keywords = (
            "quota",
            "resource_exhausted",
            "429",
            "exhausted",
            "credit",
            "rate limit",
            "not_found",
            "invalid",
            "unauthenticated",
            "permission",
            "403",
            "404",
        )
        if any(kw in err_msg for kw in quota_keywords):
            return False
        # Treat any network failure or unexpected exception during probe as unavailable
        return False


def get_default_vision_llm(
    gemini_api_key: str | None = None,
    model: str = "gemini-3.8-flash",
    ollama_model: str | None = None,
    ollama_url: str | None = None,
) -> Any:
    """Lazy-load and instantiate vision Chat model (Gemini or Ollama) for multimodal vision triage."""
    key = gemini_api_key or os.getenv("GEMINI_API_KEY", "")
    if key:
        _suppress_afc_warning()
        from langchain_google_genai import ChatGoogleGenerativeAI

        return ChatGoogleGenerativeAI(
            model=model,
            google_api_key=key,
            temperature=0.1,
        )

    # If no Gemini key is provided, check if Ollama is configured
    if ollama_model or ollama_url:
        return get_ollama_vision_llm(
            ollama_model=ollama_model or "minicpm-v",
            ollama_url=ollama_url or "http://localhost:11434",
        )

    return None
