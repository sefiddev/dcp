<?php
// The shared vectors of the standard road (conformance/rfc9421-vectors.json) and of news (conformance/news-vectors.json).
// Run: php tests/vectors9421.php
require __DIR__ . '/../vendor/autoload.php';
use SefidDev\OpenAction\{Canon, Crypto, PublicIdentity, Sig};

$fail = 0;
function check($ok, $what) { global $fail; echo ($ok ? 'ok   ' : 'FAIL ') . $what . "\n"; if (!$ok) $fail++; }

$v = json_decode(file_get_contents(__DIR__ . '/../../conformance/rfc9421-vectors.json'), true);
$agent = PublicIdentity::parse(Crypto::SIGN_CLASSIC, $v['agent']['jwk']['x']);
$lookup = function ($signer) use ($v, $agent) { return $signer === $v['agent']['url'] ? $agent : null; };
foreach ($v['cases'] as $c) {
    $r = $c['request'];
    try {
        Sig::verify($r['method'], $r['authority'], $r['path'], $r['headers'], $r['body'], $lookup, $c['now']);
        $got = true;
    } catch (\Throwable $e) {
        $got = false;
    }
    check($got === $c['ok'], 'RFC 9421: ' . $c['name']);
}

$text = file_get_contents(__DIR__ . '/../../conformance/news-vectors.json');
$n = json_decode($text, false);
$key = Crypto::unb64($n->business->jwk->x);
foreach ($n->envelopes as $c) {
    $e = clone $c->envelope;
    $jws = $e->jws;
    unset($e->jws);
    $got = Sig::verifyJWS($jws, $key, 'dcp-news+jws') === Canon::of($e) && $e->from === $n->business->from;
    check($got === $c->ok, 'news: ' . $c->name);
}
$h = $n->webhook->headers;
$mac = base64_encode(hash_hmac('sha256', $h->{'webhook-id'} . '.' . $h->{'webhook-timestamp'} . '.' . $n->webhook->body, base64_decode(substr($n->secret, 6)), true));
check($h->{'webhook-signature'} === 'v1,' . $mac, 'news: the plain webhook is read with an HMAC and nothing of DCP');

echo $fail ? "$fail FAILED\n" : "all passed\n";
exit($fail ? 1 : 0);
