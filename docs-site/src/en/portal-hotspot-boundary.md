# Portal / Hotspot Integration Boundary

> 中文版本：[Portal / Hotspot 对接边界](../zh/portal-hotspot-boundary.md)

This chapter defines the responsibility boundary for commercial Portal / Hotspot deployments.

## Commercial boundary (updated 2026-12-03)

**The commercial edition hosts the subscriber Portal login page at `/portal`; the NAS only redirects the browser to that URL and enforces network access.**

The RADIUS chain is unchanged: the page packages the credentials into Portal V2 packets for the NAS, the NAS sends a RADIUS Access-Request to this project on UDP 1812, and the final result is decided by the NAS ACK_AUTH. The page never calls RADIUS directly and never grants network access by itself.

```text
Browser ──HTTPS──> ToughRADIUS /portal (hosted login + self-service)
                        │ Portal V2 UDP 50100 ↔ NAS UDP 2000
                        ▼
                  NAS / AC / WLAN controller ──RADIUS 1812/1813──> ToughRADIUS
```

## Responsibilities

### NAS / WLAN controller / Hotspot gateway

- HTTP/HTTPS 302, DNS redirection, DHCP Option 160/243 for unauthenticated users;
- configure the Portal Web login URL and append client IP, NAS IP and SSID parameters;
- Portal V2 protocol exchange and RADIUS Access-Request / Accounting;
- pre-auth and post-auth network admission and release.

### This project

- host the `/portal` login page and self-service screens;
- parse NAS redirect parameters and pin the client IP / NAS address into a signed binding token;
- build REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT via `internal/portal` and send them to the NAS;
- report the final success/failure from the NAS ErrCode, and issue a signed self-service session on success;
- expose only the token-bound account for self-service: session status, usage, plans, prepaid cards and password change;
- own RADIUS users, profiles, billing, orders, audit and CoA/Disconnect data.

## Still out of scope

- DHCP / DNS / DHCPv6 / Captive 302 servers remain NAS responsibilities; the reference implementations in this repository are disabled by default.
- Portal V3, H3C dialects, MAC-Trigger and NAS Portal Client remain outside the boundary unless vendor captures and interoperability evidence are provided.
- SMS, WeChat, QR codes, advertising, visitor marketing and generic CRM are not part of this system; they can be provided by a separate portal product in front of the NAS and integrated through RADIUS.
- A successful Portal auth does not mean the user is online or accounting has started; that still follows the NAS RADIUS Accounting Start.

## Multi-instance note

Portal protocol sessions and the self-service token revocation table are in-process. Multi-instance deployments need sticky routing or a shared cache; otherwise Challenge/Auth packets and revocations may land on different instances.
