const key = process.argv[2];
const origin = process.env.TASKFORGE_URL ?? "http://127.0.0.1:8080";
const headers: Record<string, string> = { "Content-Type": "application/json" };
if (process.env.API_TOKEN) {
  headers.Authorization = `Bearer ${process.env.API_TOKEN}`;
}

async function main(): Promise<void> {
  if (!key) {
    throw new Error("Usage: node examples/submit.ts IDEMPOTENCY_KEY");
  }
  let response: Response;
  try {
    response = await fetch(new URL("/api/v1/jobs", origin), {
      method: "POST",
      headers,
      signal: AbortSignal.timeout(5000),
      body: JSON.stringify({
        type: "generate_report",
        payload: { report_id: "sample", values: [3, 5, 8] },
        idempotency_key: key,
      }),
    });
  } catch {
    throw new Error("Submission failed. Check the connection and reuse the same key.");
  }
  if (response.status === 409) {
    throw new Error("Idempotency key is already associated with different input.");
  }
  if (response.status !== 200 && response.status !== 201) {
    throw new Error(`Submission returned HTTP ${response.status}`);
  }
  console.log((await response.text()).trim());
}

main().catch((error: Error) => {
  console.error(error.message);
  process.exitCode = 1;
});
