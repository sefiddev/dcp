<?php
// The Go SDK made conformance/vectors.json; the PHP SDK must read the same keys, verify the same signatures, accept
// the same handshake with the same session id, and open the same sealed messages. Run: php tests/vectors.php
require __DIR__ . '/../vendor/autoload.php';
use SefidDev\OpenAction\{Canon, Crypto, Identity, KemKey, PublicIdentity, Session};

$V = json_decode(file_get_contents(__DIR__ . '/../../conformance/vectors.json'), true);
$raw = json_decode(file_get_contents(__DIR__ . '/../../conformance/vectors.json'), false);
$fail = 0; $n = 0;
$check = function ($ok, $what) use (&$fail, &$n) { $n++; if (!$ok) { $fail++; echo "FAIL: $what\n"; } };
foreach ($V['identities'] as $v) {
    $id = new Identity(hex2bin($v['seed']));
    $check($id->publicKey()->encode() === $v['pub'], $v['alg'] . ' public key');
    $pub = PublicIdentity::parse($v['alg'], $v['pub']);
    try { $pub->verify($v['purpose'], $v['payload'], $v['sig']); $check(true, ''); } catch (Throwable $e) { $check(false, $v['alg'] . ' go signature'); }
    try { $pub->verify($v['purpose'], $v['payload'] . ' ', $v['sig']); $check(false, 'changed payload verified'); } catch (Throwable $e) { $check(true, ''); }
    try { $pub->verify($v['purpose'], $v['payload'], $id->sign($v['purpose'], $v['payload'])); $check(true, ''); } catch (Throwable $e) { $check(false, $v['alg'] . ' own signature'); }
    if ($pub->hybrid()) {
        $ed = explode('.', $v['sig'])[1];
        try { $pub->verify($v['purpose'], $v['payload'], 'oa1c.' . $ed); $check(false, 'hybrid key took a classic signature'); } catch (Throwable $e) { $check(true, ''); }
    }
}
foreach ($raw->sessions as $s) {
    $kem = new KemKey(hex2bin($s->kemSeed));
    $check($kem->publicKey() === array('alg' => $s->kemAlg, 'pub' => $s->kemPub), 'kem public key');
    $biz = new Identity(hex2bin($s->businessSeed));
    $agent = PublicIdentity::parse($s->agentAlg, $s->agentPub);
    list($sess, $ans) = Crypto::acceptSession($biz, $kem, json_encode($s->request, JSON_UNESCAPED_SLASHES), $agent, $s->hybrid, $s->time);
    $check($ans['sid'] === $s->sid, 'session id');
    $seen = array();
    $guard = function ($sid, $nonce) use (&$seen) { $k = "$sid|$nonce"; if (isset($seen[$k])) return true; $seen[$k] = 1; return false; };
    $m = array('session' => $s->sid, 'nonce' => $s->sealed->nonce, 'time' => $s->sealed->time, 'body' => hex2bin($s->sealed->body));
    $check($sess->open('POST', $s->sealed->path, $m, $guard, $s->time) === $s->sealed->plain, 'open the go message');
    try { $sess->open('POST', $s->sealed->path, $m, $guard, $s->time); $check(false, 'replay accepted'); } catch (Throwable $e) { $check(true, ''); }
    $agentSide = Session::load((array) $s->agentStore, $s->time);
    $back = $sess->seal('POST', $s->sealed->path, 'hello', $s->time);
    $check($agentSide->open('POST', $s->sealed->path, $back, null, $s->time) === 'hello', 'the agent opens what php seals');
    $flipped = (array) $s->request; $flipped['alg'] = $s->hybrid ? 'x25519' : 'x25519+mlkem768';
    try { Crypto::acceptSession($biz, $kem, json_encode($flipped, JSON_UNESCAPED_SLASHES), $agent, false, $s->time); $check(false, 'flipped alg accepted'); } catch (Throwable $e) { $check(true, ''); }
}
foreach ($V['canonical'] as $in => $want) $check(Canon::text($in) === $want, "canonical $in => " . Canon::text($in));
// the discovery document's ETag (decision 0251): the same tag as Go for the same bytes, 304 for it and 200 for another
foreach ($V['etag'] as $in => $want) $check(\SefidDev\OpenAction\Server::etag((string) $in) === $want, "etag $in");
$check(\SefidDev\OpenAction\Server::etagMatch('"x", W/"y"', '"y"') && \SefidDev\OpenAction\Server::etagMatch('*', '"y"') && !\SefidDev\OpenAction\Server::etagMatch('', '"y"'), 'etag match');
// a store signs its document once across requests (docCache), so two requests give one tag, and 304 for it
$store = array();
$cache = function ($key, $make) use (&$store) { if (!isset($store[$key])) $store[$key] = $make(); return $store[$key]; };
$s0 = $raw->sessions[0];
$mk = function () use ($cache, $s0) { return new \SefidDev\OpenAction\Server(array('name' => 'PHP shop', 'endpoint' => 'https://shop.example/oa', 'host' => 'shop.example',
    'identity' => new Identity(hex2bin($s0->businessSeed)), 'signKid' => 's1', 'kems' => array('k1' => new KemKey(hex2bin($s0->kemSeed))),
    'agents' => function () { return null; }, 'tools' => array(), 'docCache' => $cache)); };
list($st1, $h1, $b1) = $mk()->discoveryResponse();
list($st2, $h2, $b2) = $mk()->discoveryResponse($h1['ETag']);
$check($st1 === 200 && strlen($b1) > 1000 && $h1['ETag'] === \SefidDev\OpenAction\Server::etag($b1) && count($store) === 1, 'discovery 200 with its tag, signed once');
$check($st2 === 304 && $b2 === '' && $h2['ETag'] === $h1['ETag'], 'discovery 304 for its tag from a second request');
echo $fail ? "php vectors: $fail of $n failed\n" : "php vectors: $n of $n\n";
exit($fail ? 1 : 0);
