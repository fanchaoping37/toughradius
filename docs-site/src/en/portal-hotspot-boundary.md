# Portal / Hotspot Integration Boundary

> 中文版本：[Portal / Hotspot 对接边界](../zh/portal-hotspot-boundary.md)

This chapter defines the responsibility boundary for commercial Portal / Hotspot deployments.

## Commercial boundary (updated 2026-12-03)

**The commercial edition hosts the subscriber Portal login pages: `/index` (generic direct-visit entry) and `/indexv1` / `/indexv2` / `/indexv3` … (one page path per NAS; `/portal` is kept for compatibility). The NAS only redirects the browser to that URL and enforces network access.**

Every page path maps to a specific NAS through `portal_nas.login_path`. This solves the case where a user types a URL manually without knowing which NAS applies, or types a page that does not match the NAS; the page also offers an "access device" selector so the choice can be corrected before authentication.

The RADIUS chain is unchanged: the page packages the credentials into Portal V2 packets for the NAS, the NAS sends a RADIUS Access-Request to this project on UDP 1812, and the final result is decided by the NAS ACK_AUTH. The page never calls RADIUS directly and never grants network access by itself.

**Port design (mainstream commercial practice, no split)**: the project listens on a **single UDP 50100 socket** — it receives ACK / NTF / STATUS / MAC_QUERY (0x30, type 48) from the NAS and also uses the same socket as the local source port for outbound REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT / AFF_ACK_AUTH / ACK_MAC_QUERY (0x31). The destination is always NAS UDP 2000. On Huawei devices, `port 50100` defines "the destination port used when the device sends packets to the Portal Server", not a reply based on the request source port; Huawei iMaster NCE-Campus (fixed 50100), H3C iMC and Volcano Feilian do not split the port either. RADIUS Access-Request still goes from the NAS to this project on 1812.

```text
Browser ──HTTPS──> ToughRADIUS /index | /indexv1… (hosted login + self-service)
                        │ single UDP 50100 shared for RX/TX ↔ NAS UDP 2000
                        ▼
                  NAS / AC / WLAN controller ──RADIUS 1812/1813──> ToughRADIUS
```

## Two entry modes and terminal information

| Entry | Trigger | Terminal information | Target NAS |
|---|---|---|---|
| **NAS push** | The user opens any external site, the NAS intercepts it and 302-redirects to the configured login URL | Taken from URL parameters: `nasip` / `wlanuserip` / `usermac` / `ssid` / `url` (plus Huawei `ac-ip`/`uaddress`/`umac`, H3C `user-ipaddress`/`user-mac`, CMCC `wlanacip` aliases); `nasip` must match the `portal_nas` allowlist | Exact match on `nasip` |
| **Direct visit** | The user types `http://<server>/index` or `/indexvN` directly; the NAS does not intercept or append parameters | No URL parameters; the terminal IP is taken **only from the TCP source address** and IP parameters in the URL are ignored (anti-spoofing). Only NAT / reverse-proxy setups may override it via `trust_client_ip_hint` | From the page path `portal_nas.login_path` / `default_profile`, or from the in-page selector |

Building REQ_CHALLENGE / REQ_AUTH for the NAS requires only **terminal IP + account + password**; the Challenge step is handled automatically by the server.

## Responsibilities

### NAS / WLAN controller / Hotspot gateway

- HTTP/HTTPS 302, DNS redirection, DHCP Option 160/243 for unauthenticated users;
- configure the Portal Web login URL (one `/indexvN` per device) and append client IP, NAS IP, MAC, SSID and original URL parameters on redirect;
- Portal V2 protocol exchange and RADIUS Access-Request / Accounting;
- pre-auth and post-auth network admission and release.

### This project

- host the `/index` and `/indexv1`~`/indexv99` (`/portal` compatibility) login page and self-service screens;
- parse terminal information for both entry modes and pin the terminal IP, target NAS, entry mode and Profile into a signed `binding_token` (10 minutes);
- build REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT via `internal/portal` and send them to the NAS;
- report the final success/failure from the NAS ErrCode, and issue a signed self-service session on success;
- expose only the token-bound account for self-service: session status, usage, plans, prepaid cards and password change;
- optional **MAC-first authentication**: handle Portal V2 standard `MAC_QUERY 0x30` (type 48) on the same 50100 socket and reply with `ACK_MAC_QUERY 0x31`; an interactive login writes a `portal_mac_binding` afterwards, never stores the user's plaintext password, is disabled by default and requires a dedicated RADIUS-side MAC credential plus real-device capture verification;
- own RADIUS users, profiles, billing, orders, audit and CoA/Disconnect data.

## Still out of scope

- DHCP / DNS / DHCPv6 / Captive 302 servers remain NAS responsibilities; the reference implementations in this repository are disabled by default.
- Portal V3, H3C dialects, **PROJECT-JAVA private MAC-Trigger (Type 48/49/52)** and NAS Portal Client remain outside the boundary unless vendor captures and interoperability evidence are provided. **Note**: the numbers 48/49 are shared, but what this project implements is the Portal V2 standard `MAC_QUERY` / `ACK_MAC_QUERY`, not the private MAC-Trigger protocol family — an identical number is not evidence of compatibility.
- SMS, WeChat, QR codes, advertising, visitor marketing and generic CRM are not part of this system; they can be provided by a separate portal product in front of the NAS and integrated through RADIUS.
- A successful Portal auth does not mean the user is online or accounting has started; that still follows the NAS RADIUS Accounting Start.

## Multi-instance note

Portal protocol sessions and the self-service token revocation table are in-process. Multi-instance deployments need sticky routing or a shared cache; otherwise Challenge/Auth packets, MAC_QUERY sessions and revocations may land on different instances.
