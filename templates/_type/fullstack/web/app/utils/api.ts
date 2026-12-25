import createClient from "openapi-fetch";
import type { Client } from "openapi-fetch";

import type { components, paths } from "../generated/api";

export type ApiClient = Client<paths>;

type ErrorResponse = components["schemas"]["ErrorResponse"];

/** The API's own codes, and one for an answer that came from something else, such as a proxy. */
export type ApiErrorCode = ErrorResponse["errorCode"] | "UNEXPECTED_RESPONSE";

/** The API refused the request. Branch on `errorCode`, never on `message`. */
export class ApiError extends Error {
  override readonly name = "ApiError";
  readonly status: number;
  readonly errorCode: ApiErrorCode;
  /** One entry per field that failed validation. Empty for every other error. */
  readonly details: NonNullable<ErrorResponse["details"]>;

  constructor(status: number, body: unknown) {
    const envelope = isErrorResponse(body) ? body : undefined;
    super(envelope?.message ?? `Unexpected response with status ${status}`);
    this.status = status;
    this.errorCode = envelope?.errorCode ?? "UNEXPECTED_RESPONSE";
    this.details = envelope?.details ?? [];
  }
}

/** Whether the API refused a request for the reason that `errorCode` names. */
export function isRefusal(error: unknown, errorCode: ApiErrorCode): error is ApiError {
  return error instanceof ApiError && error.errorCode === errorCode;
}

function isErrorResponse(body: unknown): body is ErrorResponse {
  return typeof body === "object" && body !== null && "errorCode" in body && "message" in body;
}

/** Sends the refresh cookie with every request. `customFetch` can do the rest. */
export function createApiClient(
  baseUrl: string,
  customFetch?: (request: Request) => Promise<Response>,
): ApiClient {
  return createClient<paths>({ baseUrl, credentials: "include", fetch: customFetch });
}

type SuccessfulResult = { data: unknown; error?: never; response: Response };
type FailedResult = { data?: never; error: unknown; response: Response };

/**
 * Returns the body of a successful response, or `undefined` when it has none. Throws `ApiError` when
 * the API refuses the request, and the error from `fetch` when no answer arrives.
 */
export function unwrap<Result extends SuccessfulResult | FailedResult>(
  request: Promise<Result>,
): Promise<Extract<Result, SuccessfulResult>["data"]>;
export async function unwrap(request: Promise<SuccessfulResult | FailedResult>): Promise<unknown> {
  const result = await request;
  if ("error" in result) throw new ApiError(result.response.status, result.error);
  return result.data;
}
