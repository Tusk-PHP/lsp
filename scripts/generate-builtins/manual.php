<?php

declare(strict_types=1);

/**
 * Every entity defined in a doc-en checkout, by name, with the ones the
 * manual's text takes from doc-base added: the constants true, false and
 * null, the type names and a few words. Entities that name a file (SYSTEM)
 * are left out: they're whole pages, not phrases.
 *
 * @return array<string, string>
 */
function manualEntities(string $docs): array
{
    $entities = [
        'true' => '<constant>true</constant>',
        'false' => '<constant>false</constant>',
        'null' => '<constant>null</constant>',
        'integer' => '<type>int</type>',
        'boolean' => '<type>bool</type>',
        'foreach' => '<literal>foreach</literal>',
        'php.ini' => '<filename>php.ini</filename>',
        'nbsp' => ' ',
    ];
    foreach (['string', 'array', 'resource', 'float', 'object', 'bool', 'int', 'callable', 'iterable', 'mixed'] as $type) {
        $entities[$type] = "<type>{$type}</type>";
    }
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($docs, FilesystemIterator::SKIP_DOTS));
    foreach ($files as $file) {
        if ($file->getExtension() !== 'ent') {
            continue;
        }
        $source = (string) file_get_contents($file->getPathname());
        preg_match_all('/<!ENTITY\s+([\w.\-]+)\s+(?:\'([^\']*)\'|"([^"]*)")\s*>/s', $source, $matches, PREG_SET_ORDER);
        foreach ($matches as $m) {
            $entities[$m[1]] ??= ($m[2] ?? '') !== '' ? $m[2] : ($m[3] ?? '');
        }
    }
    return $entities;
}

/**
 * Expands the manual's entities in $xml, nested ones too. An entity the
 * checkout doesn't define is dropped, but XML's own are kept.
 *
 * @param array<string, string> $entities
 */
function expandManualEntities(string $xml, array $entities): string
{
    for ($round = 0; $round < 5; $round++) {
        $expanded = preg_replace_callback('/&([A-Za-z][\w.\-]*);/', static function (array $m) use ($entities): string {
            if (in_array($m[1], ['lt', 'gt', 'amp', 'quot', 'apos'], true)) {
                return $m[0];
            }
            return $entities[$m[1]] ?? '';
        }, $xml);
        if ($expanded === $xml) {
            break;
        }
        $xml = $expanded;
    }
    return $xml;
}

/**
 * Elements whose text the manual sets as code; a function or method gets
 * "()" after its name and a parameter a "$" before it.
 */
const MANUAL_CODE_ELEMENTS = [
    'constant', 'type', 'literal', 'classname', 'interfacename', 'enumname', 'varname', 'code',
    'filename', 'property', 'command', 'option', 'computeroutput', 'userinput', 'systemitem',
    'envar', 'exceptionname', 'modifier', 'replaceable', 'enumidentifier',
];

/** Elements that start a block inside a paragraph: lists, notes, examples, tables. */
const MANUAL_BLOCK_ELEMENTS = [
    'itemizedlist', 'orderedlist', 'variablelist', 'simplelist', 'note', 'warning', 'caution', 'tip',
    'important', 'example', 'informalexample', 'programlisting', 'screen', 'table', 'informaltable',
    'segmentedlist', 'blockquote', 'methodsynopsis', 'para', 'simpara',
];

/**
 * The inline text of $node as Markdown, leaving out the blocks inside it.
 */
function manualInline(DOMNode $node): string
{
    $out = '';
    foreach ($node->childNodes as $child) {
        if ($child instanceof DOMText) {
            $out .= escapeManualMarkdown($child->data);
            continue;
        }
        if (!$child instanceof DOMElement) {
            continue;
        }
        $name = $child->localName;
        if (in_array($name, MANUAL_BLOCK_ELEMENTS, true)) {
            continue;
        }
        $text = trim(preg_replace('/\s+/', ' ', $child->textContent));
        $out .= match (true) {
            $text === '' => '',
            $name === 'function', $name === 'methodname' => '`' . preg_replace('/\(\)$/', '', $text) . '()`',
            $name === 'parameter' => '`$' . ltrim($text, '$') . '`',
            in_array($name, MANUAL_CODE_ELEMENTS, true) => '`' . $text . '`',
            $name === 'emphasis' && $child->getAttribute('role') === 'strong' => '**' . manualInline($child) . '**',
            $name === 'emphasis' => '*' . manualInline($child) . '*',
            default => manualInline($child),
        };
    }
    return $out;
}

function escapeManualMarkdown(string $text): string
{
    return addcslashes($text, '\\*_[]<>`');
}

/**
 * A paragraph's text on one line. A paragraph that leads into a list it
 * contains ("Potential keys are:") loses that last sentence, since the list
 * isn't kept.
 */
function manualParagraph(DOMElement $para): string
{
    $text = trim(preg_replace('/\s+/', ' ', manualInline($para)));
    if (str_ends_with($text, ':')) {
        $cut = strrpos($text, '. ');
        $text = $cut === false ? '' : substr($text, 0, $cut + 1);
    }
    return $text;
}

/**
 * The paragraphs directly inside $node, in order.
 *
 * @return list<DOMElement>
 */
function manualParagraphs(DOMNode $node): array
{
    $paras = [];
    foreach ($node->childNodes as $child) {
        if ($child instanceof DOMElement && in_array($child->localName, ['para', 'simpara'], true)) {
            $paras[] = $child;
        }
    }
    return $paras;
}

/**
 * The first paragraph of $node with text, and the second too when the first
 * is too short to say much on its own.
 */
function manualLead(DOMNode $node): string
{
    $lead = '';
    foreach (manualParagraphs($node) as $para) {
        $text = manualParagraph($para);
        if ($text === '') {
            continue;
        }
        $lead = $lead === '' ? $text : $lead . ' ' . $text;
        if (strlen($lead) >= 80) {
            break;
        }
    }
    return $lead;
}

/**
 * What hover shows of one reference page: its one-line purpose, each
 * parameter's first paragraph and the lead of its return values.
 *
 * @return array{names: list<string>, doc: array{s: string, p?: list<array{0: string, 1: string}>, r?: string}}|null
 */
function manualEntry(DOMDocument $dom): ?array
{
    $xpath = new DOMXPath($dom);
    $xpath->registerNamespace('db', 'http://docbook.org/ns/docbook');
    $names = [];
    foreach ($xpath->query('/db:refentry/db:refnamediv/db:refname') as $refname) {
        $name = trim($refname->textContent);
        if (preg_match('/^[\\\\\w]+(::\w+)?$/', $name)) {
            $names[] = strtolower(ltrim($name, '\\'));
        }
    }
    $purpose = $xpath->query('/db:refentry/db:refnamediv/db:refpurpose')->item(0);
    if ($names === [] || $purpose === null) {
        return null;
    }
    $summary = trim(preg_replace('/\s+/', ' ', manualInline($purpose)));
    if ($summary === '') {
        return null;
    }
    if (!preg_match('/[.!?]$/', $summary)) {
        $summary .= '.';
    }
    $doc = ['s' => $summary];

    foreach ($xpath->query('/db:refentry/db:refsect1[@role="parameters"]//db:varlistentry') as $entry) {
        $item = $xpath->query('db:listitem', $entry)->item(0);
        $text = $item === null ? '' : manualLead($item);
        if ($text === '') {
            continue;
        }
        foreach ($xpath->query('db:term//db:parameter', $entry) as $parameter) {
            $doc['p'][] = ['$' . ltrim(trim($parameter->textContent), '$&'), $text];
        }
    }

    $returns = $xpath->query('/db:refentry/db:refsect1[@role="returnvalues"]')->item(0);
    if ($returns !== null && ($text = manualLead($returns)) !== '') {
        $doc['r'] = $text;
    }
    return ['names' => $names, 'doc' => $doc];
}

/**
 * The hover text of every function and method page under reference/ in a
 * doc-en checkout, keyed by lower-case name ("parse_url",
 * "datetime::format").
 *
 * @return array<string, array<string, mixed>>
 */
function manualDocs(string $docs): array
{
    $entities = manualEntities($docs);
    $out = [];
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($docs . '/reference', FilesystemIterator::SKIP_DOTS));
    $paths = [];
    foreach ($files as $file) {
        if ($file->getExtension() === 'xml') {
            $paths[] = $file->getPathname();
        }
    }
    sort($paths, SORT_STRING);
    foreach ($paths as $path) {
        $xml = (string) file_get_contents($path);
        if (!str_contains($xml, '<refentry')) {
            continue;
        }
        $dom = new DOMDocument();
        if (!@$dom->loadXML(expandManualEntities($xml, $entities), LIBXML_NONET)) {
            continue;
        }
        $entry = manualEntry($dom);
        if ($entry === null) {
            continue;
        }
        foreach ($entry['names'] as $name) {
            $out[$name] ??= $entry['doc'];
        }
    }
    ksort($out, SORT_STRING);
    return $out;
}

return [
    'name' => 'manual',
    'usage' => 'php scripts/generate-builtins.php manual --docs=DIR --output=internal/symbols/builtin_manual.json.gz',
    'help' => '  manual        Read the function and method pages of a checkout of
                https://github.com/php/doc-en in --docs and write what hover
                shows of each (summary, parameters, return value) as gzipped
                JSON. The text is the PHP manual\'s, under CC BY 3.0.
',
    'run' => static function (array $options): void {
        if ($options['docs'] === null || $options['output'] === null) {
            fwrite(STDERR, "manual needs --docs and --output.\n");
            exit(1);
        }
        $json = json_encode(manualDocs($options['docs']), JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE | JSON_THROW_ON_ERROR);
        writeOutput(gzencode($json, 9), $options['output']);
    },
];
