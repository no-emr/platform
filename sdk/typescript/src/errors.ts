/** Base class for errors from this package */
export class NoEMRError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

/** The API answered with an error; code is the API's error code (INVALID_FACTS, WRONG_PASSCODE, ...) */
export class APIError extends NoEMRError {
  readonly status: number;
  readonly code: string;
  readonly details: Record<string, unknown>;
  /** Seconds to wait, when the API sent Retry-After */
  readonly retryAfter?: number;

  constructor(status: number, code: string, message: string, details: Record<string, unknown> = {}, retryAfter?: number) {
    super(`noemr api ${status} ${code}: ${message}`.trim());
    this.status = status;
    this.code = code;
    this.details = details;
    this.retryAfter = retryAfter;
  }
}

/** A webhook delivery was not signed with the secret, was altered, or is too old */
export class InvalidSignature extends NoEMRError {}

/** A share copy could not be opened: wrong key, another share's copy, or not a copy */
export class ShareError extends NoEMRError {}
