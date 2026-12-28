<?php
// A business's own tools (spec §5.1): the helper's shape and limits. Run: php tests/owntools.php
require __DIR__ . '/../vendor/autoload.php';
require_once __DIR__ . '/../src/OwnTools.php';
use SefidDev\OpenAction\OwnTools;

$fail = 0;
function check($ok, $what) { global $fail; echo ($ok ? 'ok   ' : 'FAIL ') . $what . "\n"; if (!$ok) $fail++; }
function throws($f) { try { $f(); return false; } catch (\Throwable $e) { return true; } }
$h = function ($c) { return array(); };

$w = OwnTools::make('booking.reserve', 'When the patient wants a time with a doctor.', null, true, $h);
check($w['meta'] === array('when' => 'When the patient wants a time with a doctor.', 'confirm' => 'yes', 'read' => false), 'a write confirms and does not read');
$r = OwnTools::make('hours', 'When someone asks the opening hours.', null, false, $h);
check($r['meta']['confirm'] === 'none' && $r['meta']['read'] === true && $r['inputSchema'] === array('type' => 'object'), 'a read');
check(throws(function () use ($h) { OwnTools::make('orders.track', 'x', null, true, $h); }), 'a common name with the wrong kind');
check(throws(function () use ($h) { OwnTools::make('x', str_repeat('a', OwnTools::MAX_WHEN + 1), null, false, $h); }), 'when too long');
check(throws(function () use ($h) { OwnTools::make('x', '', null, false, $h); }), 'no when');
check(throws(function () use ($h) { OwnTools::make('x', 'ok', array('d' => str_repeat('a', OwnTools::MAX_SCHEMA)), false, $h); }), 'schema too big');
exit($fail ? 1 : 0);
