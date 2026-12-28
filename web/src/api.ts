/** Why a request to the JSON API failed; docs/design/06-web.md. */
export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

/**
 * Asks the JSON API to change something. Throws an ApiError, whose
 * message is meant for the reader.
 */
export async function send(
  method: "POST" | "PUT" | "DELETE",
  path: string,
  body?: object,
): Promise<void> {
  let response: Response;
  try {
    response = await fetch(`/api/v1${path}`, {
      method,
      ...(body && {
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      }),
    });
  } catch {
    throw new ApiError("unreachable", "mikao cannot be reached.");
  }
  if (response.ok) return;
  let error: { code: string; message: string };
  try {
    error = (await response.json()).error;
    if (typeof error.message !== "string") throw new Error("no message");
  } catch {
    // From a proxy, for example.
    throw new ApiError("unknown", `mikao answered ${response.status}.`);
  }
  throw new ApiError(error.code, error.message);
}
