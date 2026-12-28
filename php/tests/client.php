<?php
// The PHP client (a business acting as an agent, spec §3.1) against the Go server, on the real wire.
// Run: php tests/client.php   (builds ../go/cmd/oa-testserver with go)
require __DIR__ . '/../vendor/autoload.php';
use SefidDev\OpenAction\{Client, Identity};

$bin = sys_get_temp_dir() . '/oa-testserver-php';
exec('cd ' . escapeshellarg(__DIR__ . '/../../go') . ' && go build -o ' . escapeshellarg($bin) . ' ./cmd/oa-testserver 2>&1', $out, $rc);
if ($rc) { echo "FAIL: go build\n" . implode("\n", $out) . "\n"; exit(1); }
$me = Identity::generate(true);
$myURL = 'https://shop.example/.well-known/open-action.json';
$env = array_merge(getenv(), array('OA_AGENT_URL' => $myURL, 'OA_AGENT_ALG' => $me->publicKey()->alg, 'OA_AGENT_PUB' => $me->publicKey()->encode()));
$proc = proc_open(array($bin), array(1 => array('pipe', 'w')), $pipes, null, $env);
preg_match('/PORT (\d+)/', fgets($pipes[1]), $m);
$base = 'http://127.0.0.1:' . $m[1];
$http = function ($method, $url, array $headers, $body) {
    $h = array();
    foreach ($headers as $k => $v) $h[] = "$k: $v";
    $ctx = stream_context_create(array('http' => array('method' => $method, 'header' => implode("\r\n", $h), 'content' => $body, 'ignore_errors' => true, 'timeout' => 20)));
    $out = file_get_contents($url, false, $ctx);
    $status = 0; $rh = array();
    $lines = http_get_last_response_headers(); // PHP 8.4+, the test runner only
    foreach ((array) $lines as $line) {
        if (preg_match('#^HTTP/\S+ (\d+)#', $line, $mm)) $status = (int) $mm[1];
        elseif (strpos($line, ':') !== false) { list($k, $v) = explode(':', $line, 2); $rh[strtolower(trim($k))] = trim($v); }
    }
    return array($status, $rh, (string) $out);
};
$pins = array(); $sessions = array();
$c = new Client(array('identity' => $me, 'agentURL' => $myURL, 'http' => $http,
    'pinGet' => function ($u) use (&$pins) { return $pins[$u] ?? null; }, 'pinSet' => function ($u, $k) use (&$pins) { $pins[$u] = $k; },
    'sessionGet' => function ($u) use (&$sessions) { return $sessions[$u] ?? null; }, 'sessionPut' => function ($u, $st) use (&$sessions) { $sessions[$u] = $st; }));
$fail = 0; $n = 0;
$check = function ($ok, $what) use (&$fail, &$n) { $n++; if (!$ok) { $fail++; echo "FAIL: $what\n"; } };
$doc = "$base/.well-known/open-action.json";
$r = $c->call($doc, 'payment.result', array('orderId' => '1001', 'status' => 'paid'));
$check(($r['structuredContent']['status'] ?? '') === 'done' && $r['structuredContent']['data']['args']['orderId'] === '1001' && $r['structuredContent']['data']['agent'] === $myURL, 'payment.result: ' . json_encode($r));
$check(($pins[$doc]['alg'] ?? '') === 'ed25519+mldsa65', 'pinned hybrid');
$r = $c->call($doc, 'notify', array('title' => 'سلام'));
$check(($r['structuredContent']['data']['args']['title'] ?? '') === 'سلام', 'notify over the kept session');
// a fresh client (a new PHP request) uses the stored session
$c2 = new Client(array('identity' => $me, 'agentURL' => $myURL, 'http' => $http,
    'pinGet' => function ($u) use (&$pins) { return $pins[$u] ?? null; }, 'pinSet' => function ($u, $k) {},
    'sessionGet' => function ($u) use (&$sessions) { return $sessions[$u] ?? null; }, 'sessionPut' => function ($u, $st) {}));
$r = $c2->call($doc, 'notify', array('title' => 'دوباره'));
$check(($r['structuredContent']['data']['args']['title'] ?? '') === 'دوباره', 'a stored session in a new process');
// an input_required answer goes back with the person's answer (inputResponses)
$r = $c->call($doc, 'ask.postcode', array());
$check(($r['resultType'] ?? '') === 'input_required', 'ask.postcode asks: ' . json_encode($r));
$r = $c->call($doc, 'ask.postcode', array(), array(), array('postcode' => array('action' => 'accept', 'content' => array('postcode' => '12345'))));
$check(($r['structuredContent']['status'] ?? '') === 'done' && strpos(json_encode($r['structuredContent']['data']), '12345') !== false, 'the answer reached the tool: ' . json_encode($r));
try { (new Client(array('identity' => Identity::generate(true), 'agentURL' => 'https://evil.example/x.json', 'http' => $http, 'pinGet' => function () { return null; }, 'pinSet' => function () {})))->call($doc, 'notify', array()); $check(false, 'unknown agent got in'); } catch (Throwable $e) { $check(strpos($e->getMessage(), '-32012') !== false, 'unknown agent refused: ' . $e->getMessage()); }
proc_terminate($proc);
echo $fail ? "php client: $fail of $n failed\n" : "php client: $n of $n\n";
exit($fail ? 1 : 0);
