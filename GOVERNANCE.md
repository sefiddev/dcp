# Who decides about DCP

**Today: one company.** Sefid wrote the specification and the three SDKs, runs the only production pair, and decides what goes in. It says so here because a reader should know it before building on DCP. The rules below bind that company too, and they change by themselves as others arrive. Nobody has to ask for it.

## What does not depend on who decides

- **The license.** Everything here is Apache-2.0, with its patent grant. Anyone may implement DCP, change it and sell with it, and needs no permission. A copy that differs from the specification should not call itself DCP 1.x.
- **Version 1 stays readable for ten years.** Sefid's own agent and the SDKs in this repository will go on reading every 1.x document, tool, type and envelope until at least **31 December 2036**. In version 1 nothing is removed and no meaning changes ([§1 and §11.1](spec/dcp-1.0.md#1-the-iron-rules-forever)). The one exception was announced a year ahead: the older sealed road of Appendix C ends on 31 December 2027.
- **No gate.** There is no fee, no membership, no registry that must accept you and no certificate. `dcp check` and the vectors are the whole test.
- **In the open.** Every change to the specification is a pull request with its reason, open at least 14 days ([CONTRIBUTING](CONTRIBUTING.md)). A security fix may be merged at once and is explained afterwards.

## What changes, and when

An **independent implementation** is one written and run by people Sefid neither employs nor pays, that passes the vectors, reaches at least the level «sells» or «speaks first» in `dcp check` (or, for an agent, completes a purchase with a store that does), and is listed in [ADOPTERS.md](ADOPTERS.md). A copy of our SDK in a shop counts as an adopter, not as an implementation.

| When there is | This starts, within 30 days of the listing |
|---|---|
| **Today** | Sefid decides, by the rules above. |
| **A second independent implementation** (ours and one more) | **A vote.** Each implementation has one vote on every change to the specification, Sefid one among them. A change needs more than half of the votes and no reasoned «this breaks us» left unanswered. With two votes that means both agree. Each implementation names one person who can merge. |
| **A third** (ours and two more) | **A neutral home.** The specification, the vectors, the names and the checker are offered to an existing neutral body (the IETF, a Linux Foundation project, the W3C or one like them), chosen by the same vote. Sefid gives over the repository and whatever rights it has in the name DCP for this protocol. The offer is made within six months. If no body takes it, the vote goes on here. |

- **One organisation, one vote,** however many implementations it has.
- **A seat is lost** when an implementation has not run against the current vectors for a year; it comes back when it does.
- **This page** changes the same way as the specification. Before a second implementation exists, Sefid may make its duties here stricter and may not make them lighter.

## If Sefid stops

Under Apache-2.0 anyone may go on from a copy. If the repository has had no answer from a maintainer for 90 days, the listed implementers may name a new home by the vote above, and this page is Sefid's agreement to it.
