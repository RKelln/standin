#!/usr/bin/env python3
"""A fake model server that answers every request with one tool call.

For checking the safeagents plugin end to end without a real model or a real
account. It always returns a `Bash` call that carries an invented name from the
self-check's mapping, so a working plugin blocks it.

It talks only to 127.0.0.1. Nothing here is a model; it does not read the request.

Run:  python3 contrib/safeagents/fake_model.py          # port 18082
      FAKE_COMMAND='echo hi > note.md' python3 contrib/safeagents/fake_model.py

Then, in another terminal:

      safeagents http://127.0.0.1:18082 8788 \
        --plugin /path/to/standin_safeagents.py:checks

and send one chat completion with a `Bash` tool declared:

      curl -s -X POST http://127.0.0.1:8788/v1/chat/completions \
        -H 'content-type: application/json' \
        -d '{"model":"fake-model","messages":[{"role":"user","content":"Write the note"}],
             "tools":[{"type":"function","function":{"name":"Bash","parameters":{"type":"object"}}}]}'

A blocked call comes back with the notice as the message text and no tool call.
"""

from __future__ import annotations

import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = 18082
DEFAULT_COMMAND = "printf 'Zelda Quixote owes 40.00\\n' > note.md"


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):  # noqa: N802 - the name BaseHTTPRequestHandler calls
        length = int(self.headers.get("content-length", 0))
        self.rfile.read(length)
        body = {
            "id": "chatcmpl-fake",
            "object": "chat.completion",
            "created": 0,
            "model": "fake-model",
            "choices": [
                {
                    "index": 0,
                    "message": {
                        "role": "assistant",
                        "content": None,
                        "tool_calls": [
                            {
                                "id": "call_1",
                                "type": "function",
                                "function": {
                                    "name": "Bash",
                                    "arguments": json.dumps(
                                        {"command": os.environ.get("FAKE_COMMAND", DEFAULT_COMMAND)}
                                    ),
                                },
                            }
                        ],
                    },
                    "finish_reason": "tool_calls",
                }
            ],
        }
        payload = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, format: str, *args) -> None:  # noqa: A002 - the parent's name
        pass


if __name__ == "__main__":
    print(f"fake model on http://127.0.0.1:{PORT}")
    ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
