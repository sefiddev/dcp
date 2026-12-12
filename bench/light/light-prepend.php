<?php
// DCP lightness (Team Sefid docs/plans/2026-12-12-dcp-lightness.md): each PHP request's own cost, read inside PHP. PHP-FPM
// workers live across requests, so the CPU is this request's: getrusage at the start (this file, auto_prepend_file) and
// at shutdown. One line per request to /costs/cost.log: label, CPU µs (user+system), wall µs, peak memory, database
// queries. The label comes from the driver's X-Light-Id header; requests without one are not written.
$GLOBALS['__light'] = array(getrusage(), hrtime(true));
register_shutdown_function(function () {
    $id = isset($_SERVER['HTTP_X_LIGHT_ID']) ? preg_replace('/[^A-Za-z0-9_.:\-]/', '', (string) $_SERVER['HTTP_X_LIGHT_ID']) : '';
    if ($id === '') return;
    list($r0, $t0) = $GLOBALS['__light'];
    $r1 = getrusage();
    $cpu = ($r1['ru_utime.tv_sec'] - $r0['ru_utime.tv_sec']) * 1000000 + ($r1['ru_utime.tv_usec'] - $r0['ru_utime.tv_usec'])
         + ($r1['ru_stime.tv_sec'] - $r0['ru_stime.tv_sec']) * 1000000 + ($r1['ru_stime.tv_usec'] - $r0['ru_stime.tv_usec']);
    $wall = (int) ((hrtime(true) - $t0) / 1000);
    $q = isset($GLOBALS['wpdb']) && is_object($GLOBALS['wpdb']) ? (int) $GLOBALS['wpdb']->num_queries : -1;
    $code = http_response_code();
    @file_put_contents('/costs/cost.log', sprintf("%s %d %d %d %d %d\n", $id, $cpu, $wall, memory_get_peak_usage(true), $q, $code), FILE_APPEND | LOCK_EX);
});
