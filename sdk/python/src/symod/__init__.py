"""Symod's Python SDK: send traces to Symod, score them, run experiments.

    import symod
    symod.register(base_url="http://localhost:8338", api_key="smd_...", project="travel-agent")
    symod.run_experiment("prompt-v2", data=questions, task=answer, scorers=[correct])
    symod.score("user_feedback", value=False, source="human", trace_id=saved_trace_id)
"""

from ._experiment import ExperimentResult, ItemResult, arun_experiment, run_experiment
from ._register import flush, register
from ._scores import SymodError, current_trace_id, score

try:
    from importlib.metadata import version as _version

    __version__ = _version("symod")
except Exception:  # not installed (run from the source tree)
    __version__ = "0.0.0"

__all__ = [
    "ExperimentResult",
    "ItemResult",
    "SymodError",
    "arun_experiment",
    "current_trace_id",
    "flush",
    "register",
    "run_experiment",
    "score",
]
