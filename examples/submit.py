import json
import os
import sys
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


def submit(key: str) -> None:
    origin = os.getenv("TASKFORGE_URL", "http://127.0.0.1:8080").rstrip("/")
    headers = {"Content-Type": "application/json"}
    if token := os.getenv("API_TOKEN"):
        headers["Authorization"] = f"Bearer {token}"
    body = json.dumps(
        {
            "type": "generate_report",
            "payload": {"report_id": "sample", "values": [3, 5, 8]},
            "idempotency_key": key,
        }
    ).encode()
    request = Request(f"{origin}/api/v1/jobs", data=body, headers=headers, method="POST")
    try:
        with urlopen(request, timeout=5) as response:
            print(response.read(256 << 10).decode().strip())
    except HTTPError as error:
        error.close()
        if error.code == 409:
            sys.exit("Idempotency key is already associated with different input.")
        sys.exit(f"Submission returned HTTP {error.code}")
    except (URLError, TimeoutError):
        sys.exit("Submission failed. Check the connection and reuse the same key.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: python examples/submit.py IDEMPOTENCY_KEY")
    submit(sys.argv[1])
