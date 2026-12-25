# Use same-site browser sessions

The web application keeps access tokens in memory and restores sessions through the API's HttpOnly refresh cookie. Retaining the existing `SameSite=Strict` policy means the two applications can deploy separately but must share a site for cookie authentication.

[ADR 0011](0011-share-sessions-across-transports.md) revokes a session on refresh token reuse. Coordinate refreshes across requests and tabs, and clear signed-in state across tabs on logout or confirmed revocation.
