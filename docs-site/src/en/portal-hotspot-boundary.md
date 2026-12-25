# Portal / Hotspot Integration Boundary

> 中文版本：[Portal / Hotspot 对接边界](../zh/portal-hotspot-boundary.md)

This chapter defines the responsibility boundary for commercial Portal / Hotspot deployments.

## Commercial boundary (two independent Portals, user-confirmed 2026-12-25)

The commercial edition hosts two independent browser applications. Their pages, HTTP APIs, authentication paths, tokens, and Web sessions must remain separate.

### Internet access authentication Portal (Auth Portal)

- A dedicated browser page collects the subscriber username and password, displays authentication/network status, and offers network logout.
- The browser submits credentials to the Auth Portal backend over HTTP/HTTPS.
- The backend uses Portal V2 UDP (this project UDP 50100 ↔ NAS UDP 2000) to perform Challenge/Auth/Logout exchanges with the NAS.
- The NAS independently sends a RADIUS Access-Request to ToughRADIUS. The RADIUS Authentication Pipeline verifies the credentials and returns Access-Accept / Access-Reject.
- Auth Portal does not read credential storage, send RADIUS packets, or invoke the RADIUS Authentication Pipeline directly.
- Network online status is based on trusted NAS/RADIUS Accounting facts. A Portal ACK is not equivalent to Accounting Start. Network logout is requested through Portal V2 Logout and confirmed by Accounting/session state.

### Subscriber self-service Portal (Self-Service Portal)

- A separate browser application provides user login, profile, account balance, plans, quotas, usage records, billing, asset flows, prepaid cards, orders/payments, password changes, and device/MAC management.
- The browser submits credentials to the Self-Service Portal backend, which calls a dedicated server-to-server authentication API owned by the ToughRADIUS user system.
- The user system internally verifies credentials through Credential / SecretVault and returns only the authentication result and minimum user identity. The Self-Service Portal must never access password columns, CredentialSecret, or SecretVault directly.
- Self-Service Portal does not call the NAS, Portal UDP, or the RADIUS network-authentication path.
- Both Portals use separate tokens, cookies, session managers, signing-key domains, and revocation state. Their login states cannot be exchanged. Self-Service Portal logout only revokes its own Web session and never disconnects network access.

### End-to-end relationship

```text
Auth Portal browser ─HTTP/HTTPS→ Auth Portal backend
    └─ Portal V2 UDP → NAS ─RADIUS Access/Accounting→ ToughRADIUS

Self-Service Portal browser ─HTTP/HTTPS→ Self-Service Portal backend
    └─ User-system authentication API → Credential / SecretVault
```

The static entry points are `/portal/auth` and `/portal/self-service`, with API namespaces `/api/v1/auth-portal/*` and `/api/v1/self-service/*`. The legacy `/portal` URL only redirects to the self-service page. Auth Portal API routes are registered but explicitly return `503 AUTH_PORTAL_NOT_READY` until Portal V2 orchestration is implemented. The Self-Service page and API namespace are split, but login still needs to move to the user-system authentication API and password changes remain to be migrated; no browser or device validation has been performed. See the [architecture baseline](../../../docs/ARCHITECTURE-BASELINE.md) and [Portal Web API contract](../../../docs/portal-web-api.md) for the normative design.

## Still out of scope

- DHCP / DNS / DHCPv6 / Captive 302 servers remain NAS responsibilities; the reference implementations in this repository are disabled by default.
- Portal V3, H3C dialects, **PROJECT-JAVA private MAC-Trigger (Type 48/49/52)** and NAS Portal Client remain outside the boundary unless vendor captures and interoperability evidence are provided. **Note**: the numbers 48/49 are shared, but what this project implements is the Portal V2 standard `MAC_QUERY` / `ACK_MAC_QUERY`, not the private MAC-Trigger protocol family — an identical number is not evidence of compatibility.
- SMS, WeChat, QR codes, advertising, visitor marketing and generic CRM are not part of this system; they can be provided by a separate portal product in front of the NAS and integrated through RADIUS.
- A successful Portal auth does not mean the user is online or accounting has started; that still follows the NAS RADIUS Accounting Start.

## Multi-instance note

Portal V2 request-correlation state, Auth Portal session state, Self-Service Portal token revocation state, and rate-limit state require separate multi-instance consistency decisions. If any remain process-local, deployments must use reliable sticky routing or move the relevant state to shared storage; the two Portals must never share a session state store.
