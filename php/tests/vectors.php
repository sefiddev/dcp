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
echo $fail ? "php vectors: $fail of $n failed\n" : "php vectors: $n of $n\n";
exit($fail ? 1 : 0);
