# ADR-001: Fail-closed exchange configuration

## Status
Accepted.

## Context
A misconfigured HIE/SHA exchange client could otherwise appear healthy and
silently drop submissions.

## Decision
`exchange.NewClient` records configuration errors and reports them on first
use. Production requires certification attestation; base URLs must be HTTPS
outside a loopback sandbox, with no embedded credentials, query or fragment.
Resource types are validated before any network call.

## Consequences
Unsafe configuration fails fast with an explicit reason instead of producing
success responses that conceal a delivery failure.
