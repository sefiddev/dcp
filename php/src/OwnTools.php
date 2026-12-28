<?php
/**
 * A business's own tools (spec §5.1, 2026-12-15): one call to make one, with the limits an agent relies on and the
 * common names of Appendix A. The array it returns goes straight into the Server's 'tools'.
 */

namespace SefidDev\OpenAction;

final class OwnTools
{
    const MAX_TOOLS = 30;
    const MAX_SCHEMA = 4096;
    const MAX_WHEN = 400;

    /** Appendix A's names (a list that only grows), each with whether it writes. */
    const COMMON = array('orders.track' => false, 'stock.notify' => true, 'refund.request' => true, 'return.start' => true,
        'request.open' => true, 'request.mine' => false, 'request.add' => true, 'request.cancel' => true, 'request.guide' => false, 'booking.slots' => false, 'booking.reserve' => true, 'booking.cancel' => true);

    /** Writes the person asked for in so many words: a request, or a word more about it, is not read back once more (§5.2). */
    const ASKED_FOR = array('request.open', 'request.add');

    /** One own tool: a write carries confirm yes and read false; throws on what an agent would drop. */
    public static function make($name, $when, $inputSchema, $writes, callable $handle)
    {
        $name = (string) $name;
        $when = (string) $when;
        if ($name === '') throw new \InvalidArgumentException('dcp: an own tool needs a name');
        if (array_key_exists($name, self::COMMON) && self::COMMON[$name] !== (bool) $writes) throw new \InvalidArgumentException('dcp: ' . $name . ' is a common name and ' . (self::COMMON[$name] ? 'writes' : 'only reads'));
        if ($when === '' || mb_strlen($when, 'UTF-8') > self::MAX_WHEN) throw new \InvalidArgumentException('dcp: when must be plain words under ' . self::MAX_WHEN . ' characters');
        if ($inputSchema === null) $inputSchema = array('type' => 'object');
        if (strlen((string) json_encode($inputSchema)) > self::MAX_SCHEMA) throw new \InvalidArgumentException('dcp: the input schema must be under ' . self::MAX_SCHEMA . ' bytes');
        return array('name' => $name, 'inputSchema' => $inputSchema, 'meta' => array('when' => $when, 'confirm' => $writes && !in_array($name, self::ASKED_FOR, true) ? 'yes' : 'none', 'read' => !$writes), 'handle' => $handle);
    }
}
