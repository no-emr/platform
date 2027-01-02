class NoEMRError(Exception):
    """Base class for errors from this package."""


class APIError(NoEMRError):
    """The API answered with an error.

    code is the API's error code (INVALID_FACTS, WRONG_PASSCODE, ...), details
    its structured details, retry_after the seconds to wait when the API sent
    Retry-After.
    """

    def __init__(self, status, code="", message="", details=None, retry_after=None):
        self.status = status
        self.code = code
        self.message = message
        self.details = details or {}
        self.retry_after = retry_after
        super().__init__(f"noemr api {status} {code}: {message}".strip())


class InvalidSignature(NoEMRError):
    """A webhook delivery was not signed with the secret, was altered, or is too old."""


class ShareError(NoEMRError):
    """A share copy could not be opened: wrong key, another share's copy, or not a copy."""
