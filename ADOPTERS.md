# Who uses DCP

This list is young, and it holds only what we can show. Last looked at: 27 December 2026.

## In production

| Since | Agent | Store | What runs | Built by |
|---|---|---|---|---|
| 8 December 2026 | [Sefid](https://sefid.dev), an AI assistant for businesses | an online bookshop with about 189,000 titles | search, cart, addresses, orders and sign-in, from the agent to the store; payment results and notices, from the store to the agent | the same team on both sides |

The news carriers of §15 are new (27 December 2026). They are tested, and not yet in production anywhere.

## Independent implementations

**The first place is free.** As far as we know, nobody outside Sefid has written one yet.

## How to be the first

1. **Pick a side.** A store is less work: a signed document, a tool that searches, and one way of telling news. «Reads» is the smallest level. Start from the [vectors](conformance), not from our code.
2. **Run** `dcp check` against it. As a stranger it needs nothing from us.
3. **Open a pull request** that adds a row here: who you are, the language, the level reached, the date, and a link to the code or to a running address. If it cannot be public, say what can be checked and by whom.
4. **What you get:** a vote on every change to the specification, equal to ours ([GOVERNANCE.md](GOVERNANCE.md)), and the name of your implementation here. Nothing else, and nothing is asked in return.

Using one of our SDKs in your shop or agent also belongs here, in the first table. Tell us if a shop would rather not be named.
