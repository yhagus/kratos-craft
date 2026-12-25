/** Explains a failure that any request can have. Handle the codes specific to a page before this. */
export function describeApiError(error: unknown): string {
  if (!(error instanceof ApiError)) {
    return "The server could not be reached. Check your connection and try again.";
  }
  if (error.errorCode === "RATE_LIMITED") {
    return "Too many attempts. Wait a few minutes and try again.";
  }
  return "Something went wrong on the server. Try again later.";
}

/** The names of the fields the API rejected. Its messages vary, so pages supply their own. */
export function rejectedFields(error: unknown): string[] {
  const isRejection = error instanceof ApiError && error.errorCode === "VALIDATION_FAILED";
  return isRejection ? error.details.map((detail) => detail.field) : [];
}

/** The message for an `email` field, or `undefined` when the API did not reject its format. */
export function describeEmailRejection(error: unknown): string | undefined {
  if (!rejectedFields(error).includes("email")) return undefined;
  return "Enter a valid email address, such as name@example.com.";
}
