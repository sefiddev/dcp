<?php
// The standard road at the business's door (spec §4.0 «Replays»): what a signed request may do the second time, under
// another spelling of its signature, at another host name; and one keyed chain that arrives twice at once.
// Run: php tests/signedroad.php
require __DIR__ . '/../vendor/autoload.php';
use SefidDev\OpenAction\{Crypto, Identity, KemKey, Protocol, PublicIdentity, Server, Sig};

$fail = 0;
function check($ok, $what) { global $fail; echo ($ok ? 'ok   ' : 'FAIL ') . $what . "\n"; if (!$ok) $fail++; }

$me = Identity::generate(false);
$agent = 'https://agent.example/.well-known/open-action.json';
$ran = 0;
$rows = array(); // the guard's table: key => when it is swept
$held = array();
$kept = array();
$opts = array(
    'name' => 'Shop', 'endpoint' => 'https://shop.example/dcp', 'host' => 'shop.example', 'identity' => Identity::generate(false), 'signKid' => 's1',
    'kems' => array('k1' => KemKey::generate(false)), 'pq' => 'preferred',
    'agents' => function ($url) use ($me, $agent) { return $url === $agent ? array('sign' => new PublicIdentity(Crypto::SIGN_CLASSIC, $me->ed25519Public(), null), 'pq' => 'preferred', 'hybrid' => false) : null; },
    'seen' => function ($who, $id, $ttl) use (&$rows) { $k = "$who|$id"; if (isset($rows[$k])) return true; $rows[$k] = $ttl; return false; },
    'claim' => function ($key, $hash = null, $ttl = 0) use (&$held) { if ($hash === null) { unset($held[$key]); return true; } if (isset($held[$key])) return false; $held[$key] = 1; return true; },
    'kept' => function ($key, $value = null, $ttl = 0) use (&$kept) { if ($value === null) return $kept[$key] ?? null; $kept[$key] = $value; return null; },
    'tools' => array(
        array('name' => 'products.search', 'meta' => array('public' => true, 'read' => true), 'handle' => function () { return Protocol::answer(Protocol::done('', array('n' => 1))); }),
        array('name' => 'orders.mine', 'meta' => array('read' => true), 'handle' => function () { return Protocol::answer(Protocol::done('', array('orders' => array('private')))); }),
        array('name' => 'cart.add', 'meta' => array(), 'handle' => function () use (&$ran) { $ran++; return Protocol::answer(Protocol::done('', array('ran' => $ran))); }),
    ),
);
$body = function ($tool, $args = array(), $id = 1, $key = '') {
    $p = array('name' => $tool, 'arguments' => (object) $args);
    if ($key !== '') $p['_meta'] = array(Protocol::META_IDEMPOTENCY => $key);
    return json_encode(array('jsonrpc' => '2.0', 'id' => $id, 'method' => 'tools/call', 'params' => $p), JSON_UNESCAPED_SLASHES);
};
$send = function ($text, $headers) use ($opts) {
    list($status, , $out) = (new Server($opts))->handle('POST', '/dcp', $headers + array('host' => 'shop.example', 'content-type' => 'application/json'), $text);
    return array($status, json_decode($out, true));
};
$sign = function ($text, $host = 'shop.example') use ($me, $agent) { return array_change_key_case(Sig::sign($me, $agent, 'POST', $host, '/dcp', $text), CASE_LOWER); };

// anybody may ask this unsigned, so its signature may come twice
$t = $body('products.search'); $h = $sign($t);
check($send($t, $h)[0] === 200 && $send($t, $h)[0] === 200, 'a public read is answered again');
check(!$rows, 'and leaves no row behind');
// about a person: once, whether it reads or writes
$t = $body('orders.mine'); $h = $sign($t);
check($send($t, $h)[1]['result']['structuredContent']['status'] === 'done', 'a private read is answered');
check($send($t, $h)[0] === 401, 'and refused the second time: its answer is plain JSON');
$t = $body('cart.add'); $h = $sign($t);
check($send($t, $h)[0] === 200 && $send($t, $h)[0] === 401 && $ran === 1, 'a write runs once');
$t = '{"jsonrpc":"2.0","id":1,"method":"dcp/pipeline","params":{"steps":[{"id":"a","name":"products.search","arguments":{}},{"id":"b","name":"orders.mine","arguments":{}}]}}'; $h = $sign($t);
check($send($t, $h)[0] === 200 && $send($t, $h)[0] === 401, 'a chain with one private read is answered once');

// the same signature written another way is the same signature, or no signature at all
$t = $body('cart.add', array('v' => 2)); $h = $sign($t);
check($send($t, $h)[0] === 200, 'the first spelling');
$s = $h['signature'];
$sig64 = substr($s, 6, -1);
$abc = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
$last = $sig64[85];
$loose = substr($sig64, 0, 85) . $abc[strpos($abc, $last) ^ 1] . '=='; // the unused bits of the last letter
check(base64_decode($loose, true) === base64_decode($sig64, true), '(two spellings of one signature)');
foreach (array('unused base64 bits' => 'sig1=:' . $loose . ':', 'no padding' => 'sig1=:' . rtrim($sig64, '=') . ':', 'a second signature beside it' => $s . ', x=:AAAA:', 'a parameter' => $s . ';a=1', 'a space' => $s . ' ', 'a line end' => $s . "\n") as $what => $v) {
    check($send($t, array('signature' => $v) + $h)[0] === 401, 'respelled with ' . $what);
}
check($ran === 2, 'none of them ran the write again');
check(min($rows) >= 2 * Sig::WINDOW + 5, 'a used signature is remembered longer than one can pass');

// a request signed for another shop, sent here under that shop's name
$t = $body('cart.add', array('v' => 3));
check($send($t, array('host' => 'other.example') + $sign($t, 'other.example'))[0] === 401, 'the Host header does not choose what was signed');
check($send($t, array('host' => '127.0.0.1:8080') + $sign($t))[0] === 200, 'and a proxy that renames the host breaks nothing');

// one keyed chain, twice at once
$chain = '{"jsonrpc":"2.0","id":7,"method":"dcp/pipeline","params":{"steps":[{"id":"a","name":"cart.add","arguments":{}}],"_meta":{"' . Protocol::META_IDEMPOTENCY . '":"chain-1"}}}';
$ran = 0;
$held["pipeline\0" . $agent . "\0chain-1"] = 1; // the first copy is still running
$r = $send($chain, $sign($chain))[1]['result']['steps'][0];
check($ran === 0 && $r['result']['structuredContent']['reason']['code'] === 'busy', 'a second copy waits, then says busy, and runs nothing');
$held = array();
$r = $send($chain, $sign($chain));
check($ran === 1 && $r[1]['result']['steps'][0]['result']['structuredContent']['status'] === 'done' && !$held, 'the chain runs and lets go');
$again = str_replace('"id":7', '"id":8', $chain);
check($send($again, $sign($again))[1]['result']['steps'][0]['result']['structuredContent']['data']['ran'] === 1 && $ran === 1, 'its retry gets the first answer');
$other = str_replace('"arguments":{}', '"arguments":{"x":1}', $chain);
check(($send($other, $sign($other))[1]['error']['code'] ?? 0) === Protocol::E_IDEMPOTENCY_CONFLICT && !$held, 'the same key for another chain is a conflict and holds nothing');

echo $fail ? "$fail FAILED\n" : "all passed\n";
exit($fail ? 1 : 0);
