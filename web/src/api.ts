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
 * Asks the JSON API for something, or to change it. Throws an ApiError,
 * whose message is meant for the reader. T is what the operation answers.
 */
export async function send<T = void>(
  method: "GET" | "POST" | "PUT" | "DELETE",
  path: string,
  body?: object,
): Promise<T> {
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
  if (response.status === 204) return undefined as T;
  let error: { code: string; message: string };
  try {
    const answer = await response.json();
    if (response.ok) return answer;
    error = answer.error;
    if (typeof error.message !== "string") throw new Error("no message");
  } catch {
    // From a proxy, for example.
    throw new ApiError("unknown", `mikao answered ${response.status}.`);
  }
  throw new ApiError(error.code, error.message);
}
