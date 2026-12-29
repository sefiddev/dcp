<?php

namespace SefidDev\OpenAction;

/**
 * Keys as one file per hour in a directory only this business can read (created with an exclusive open, so the
 * first writer wins). Never point it at a temporary directory shared with other sites.
 */
final class FileTicketKeys implements TicketKeys
{
    private $dir;

    public function __construct($dir)
    {
        $this->dir = rtrim((string) $dir, '/');
    }

    public function get($hour, $create)
    {
        $f = $this->dir . '/t' . (int) $hour . '.key';
        $k = @file_get_contents($f);
        if (is_string($k) && strlen($k) === 32) return $k;
        if (!$create) return null;
        if (!is_dir($this->dir)) @mkdir($this->dir, 0700, true);
        $h = @fopen($f, 'x');
        if ($h !== false) {
            fwrite($h, random_bytes(32));
            fclose($h);
            @chmod($f, 0600);
            foreach ((array) glob($this->dir . '/t*.key') as $old) {
                if ((int) substr(basename($old), 1) <= (int) $hour - Tickets::KEY_HOURS) @unlink($old);
            }
        }
        $k = @file_get_contents($f);
        return is_string($k) && strlen($k) === 32 ? $k : null;
    }
}
