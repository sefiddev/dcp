# Changing DCP

You do not need to agree with us, or to use Sefid, to change something here. English, in plain words, please.

| You have | Do this |
|---|---|
| A question, or a sentence nobody can understand | open an issue |
| A wrong cell in the README's table, a broken link, a typo | open a pull request |
| A bug in an SDK, the bridge or the checker | a pull request with a test that fails before it and passes after |
| A security hole | not here: [SECURITY.md](SECURITY.md) |
| A new tool name, type of news, reason code or field | a short proposal, below |
| Your own implementation | add it to [ADOPTERS.md](ADOPTERS.md); it gives you a vote ([GOVERNANCE.md](GOVERNANCE.md)) |

## A proposal, start to end

1. **Copy** [`proposals/0000-template.md`](proposals/0000-template.md) to `proposals/0000-a-few-words.md` and open a pull request. One page is enough. The pull request's number becomes the proposal's.
2. **14 days open.** Anyone may comment. A maintainer answers within 7 days.
3. **It needs three things to go in:** a real case somebody has (not «might be useful»), code in at least one SDK, and vectors another language can run.
4. **The decision** is written in the proposal itself: accepted, or not and why. Today Sefid decides; [GOVERNANCE.md](GOVERNANCE.md) says when that becomes a vote.
5. **Accepted** means: the specification with the date beside the new words, the vectors, a line in [CHANGELOG.md](CHANGELOG.md).

**Version 1 only grows.** A proposal may add an optional field, a tool, a type, a code. It may not remove or rename one, change what one means, or make an optional one required ([§11.1](spec/dcp-1.0.md#111-growing-without-breaking-2026-12-12-from-ucps-versioning-rules)). Something for your own shop needs no proposal: use your own reverse-DNS name.

**Before you add, look at UCP, ACP and MCP.** If one of them has a shape for it, the proposal says why DCP does not simply take that.

## Working on the code

- Go 1.27.5 or later, Bun, PHP 7.4 or later with Composer. The commands are in the [README](README.md#run-the-tests-yourself).
- A change to what goes over the wire is made in the specification, in the vectors (`go run ./cmd/dcp-vectors`) and in all three SDKs, or the pull request says which SDK still lacks it.
- New dependencies need a reason. The Go carriers use the standard library and the two libraries the SDK already had.
- Never put a real key, a customer's data or a real shop's address in a test.
- By opening a pull request you license it under [Apache-2.0](LICENSE) (its section 5). There is no other paper to sign.
