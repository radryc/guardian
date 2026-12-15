"""Zero-dependency Python SDK for Strata feature flags.

The client caches snapshots from strata-flags (polling or SSE) and evaluates
locally with the same resolution order and deterministic bucketing as the Go
and TypeScript SDKs.
"""

from __future__ import annotations

import json
import threading
import time
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Any, Callable, Mapping


DEFAULT = "DEFAULT"
KILL_SWITCH = "KILL_SWITCH"
DISABLED = "DISABLED"
TARGETING_MATCH = "TARGETING_MATCH"
PERCENTAGE = "PERCENTAGE"
VARIANT = "VARIANT"


@dataclass
class EvalContext:
    tenant: str = ""
    partition: str = ""
    attributes: Mapping[str, Any] | None = None


@dataclass
class Result:
    flag_key: str
    value: Any
    reason: str = DEFAULT
    variant: str = ""
    warning: str = ""


def _context_attribute(ctx: EvalContext, attribute: str) -> str:
    key = (attribute or "").strip().lower()
    if key == "tenant":
        return ctx.tenant
    if key == "partition":
        return ctx.partition
    attrs = ctx.attributes or {}
    if attribute in attrs:
        return str(attrs[attribute])
    for k, v in attrs.items():
        if k.lower() == key:
            return str(v)
    return ""


def _fnv1a32(data: str) -> int:
    h = 0x811C9DC5
    for b in data.encode("utf-8"):
        h ^= b
        h = (h * 0x01000193) & 0xFFFFFFFF
    return h


def bucket(flag_key: str, ctx: EvalContext, stickiness: Mapping[str, Any] | None = None) -> float:
    stickiness = stickiness or {}
    attribute = stickiness.get("attribute") or "user_id"
    salt = stickiness.get("salt") or ""
    key = f"{salt}:{flag_key}:{_context_attribute(ctx, attribute)}"
    return (_fnv1a32(key) % 10000) / 100.0


def _matches(rule: Mapping[str, Any], ctx: EvalContext) -> bool:
    actual = _context_attribute(ctx, rule.get("attribute", ""))
    values = [str(v) for v in (rule.get("values") or [])]
    op = rule.get("operator") or "in"
    if op == "not_in":
        return actual not in values
    if op == "equals":
        return bool(values) and actual == values[0]
    if op == "contains":
        return any(v and v in actual for v in values)
    return actual in values


def evaluate_flag(flag: Mapping[str, Any], ctx: EvalContext, default_value: Any = None) -> Result:
    key = flag.get("key", "")
    variants = flag.get("variants") or {}
    if flag.get("killSwitch"):
        if "off" in variants:
            return Result(key, variants["off"], KILL_SWITCH, "off")
        return Result(key, default_value, KILL_SWITCH)
    if flag.get("disabled"):
        return Result(key, default_value, DISABLED)
    for rule in flag.get("targeting") or []:
        if not _matches(rule, ctx):
            continue
        variant = rule.get("variant") or ""
        if not variant:
            rollout = flag.get("rollout") or {}
            if rollout.get("variant"):
                variant = rollout["variant"]
            elif "on" in variants:
                variant = "on"
            else:
                variant = flag.get("defaultVariant") or ""
        if variant in variants:
            return Result(key, variants[variant], TARGETING_MATCH, variant)
    rollout = flag.get("rollout")
    default_variant = flag.get("defaultVariant") or ""
    if rollout and float(rollout.get("percentage") or 0) > 0:
        variant = rollout.get("variant") or ("on" if "on" in variants else "")
        if variant:
            if bucket(key, ctx, rollout.get("stickiness")) < float(rollout.get("percentage") or 0):
                if variant in variants:
                    return Result(key, variants[variant], PERCENTAGE, variant)
            elif default_variant in variants:
                return Result(key, variants[default_variant], DEFAULT, default_variant)
    if default_variant in variants:
        return Result(key, variants[default_variant], DEFAULT, default_variant)
    return Result(key, default_value, DEFAULT)


class Client:
    """Cached flag client for one tenant/partition."""

    def __init__(
        self,
        base_url: str,
        token: str = "",
        tenant: str = "default",
        partition: str = "default",
        *,
        poll_interval: float = 2.0,
        timeout: float = 10.0,
        opener: Callable[..., Any] = urllib.request.urlopen,
    ) -> None:
        self.base_url = (base_url or "").rstrip("/")
        self.token = token or ""
        self.tenant = tenant or "default"
        self.partition = partition or "default"
        self.poll_interval = poll_interval
        self.timeout = timeout
        self._opener = opener
        self._lock = threading.RLock()
        self._flags: dict[str, dict[str, Any]] = {}
        self._version = 0

    @property
    def version(self) -> int:
        with self._lock:
            return self._version

    def flags(self) -> list[dict[str, Any]]:
        with self._lock:
            return [dict(v) for v in self._flags.values()]

    def set_snapshot(self, flags: list[Mapping[str, Any]], version: int = 0) -> None:
        with self._lock:
            self._flags = {str(f.get("key")): dict(f) for f in flags if f.get("key")}
            self._version = int(version)

    def _apply(self, snap: Mapping[str, Any]) -> None:
        self.set_snapshot(list(snap.get("flags") or []), int(snap.get("version") or 0))

    def refresh(self) -> None:
        if not self.base_url:
            raise ValueError("flags sdk: base URL is required")
        query = urllib.parse.urlencode({"tenant": self.tenant, "partition": self.partition})
        req = urllib.request.Request(f"{self.base_url}/v1/flags?{query}", headers={"Accept": "application/json"})
        if self.token:
            req.add_header("Authorization", f"Bearer {self.token}")
        with self._opener(req, timeout=self.timeout) as resp:
            data = json.loads(resp.read().decode("utf-8"))
        self._apply(data)

    def start_polling(self, stop: threading.Event | None = None) -> threading.Thread:
        stop = stop or threading.Event()

        def _loop() -> None:
            try:
                self.refresh()
            except Exception:
                pass
            while not stop.wait(self.poll_interval):
                try:
                    self.refresh()
                except Exception:
                    pass

        thread = threading.Thread(target=_loop, daemon=True)
        thread.start()
        return thread

    def evaluate(self, key: str, ctx: EvalContext | None = None, default_value: Any = None) -> Result:
        ctx = ctx or EvalContext()
        if not ctx.tenant:
            ctx.tenant = self.tenant
        if not ctx.partition:
            ctx.partition = self.partition
        with self._lock:
            flag = self._flags.get(key)
        if not flag:
            return Result(key, default_value, DEFAULT)
        return evaluate_flag(flag, ctx, default_value)
