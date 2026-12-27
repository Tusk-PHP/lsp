<?php

declare(strict_types=1);

/**
 * Methods whose PHP 8.0 signature has parameters 7.4 didn't take, checked by
 * calling them in a 7.4 build with more. Reflection can't tell them from the
 * parameters it leaves out of 7.4's hand-written signatures, such as all of
 * PDO::query()'s and the options of DOMDocument::save().
 *
 * @return array<string, true>
 */
function methodsWithNewParamsInPhp8(): array
{
    return array_fill_keys([
        'DOMXPath::__construct',
        'Phar::getMetadata',
        'PharData::getMetadata',
        'PharFileInfo::getMetadata',
        'ReflectionClass::getConstants',
        'ReflectionClass::getReflectionConstants',
    ], true);
}

/**
 * The parameters and return type a method has in each version. A type its
 * build doesn't declare is the oldest one a later build does: 7.4 declares
 * few, and most methods got their return type, tentative, in 8.1. So is the
 * default value of an optional parameter, which 7.4 doesn't reflect. The last
 * parameters 7.4 leaves out are PHP 8's, unless they are $newInPhp8.
 *
 * Parameters are matched by position. A name isn't enough: 8.0 calls the
 * first parameter of PDOStatement::bindValue() what 7.4 called the second. A
 * default naming a constant the version doesn't have is written as its value,
 * so PDOStatement::fetch() has 0 in 7.4, not PDO::FETCH_DEFAULT.
 *
 * @param array<string, array{0:list<array{0:string, 1:string, 2:?array, 3:bool, 4:bool, 5:bool}>, 1:string}> $declared by version, oldest first
 * @param array<string, array<string, true>> $constants the constants, Class::NAME for a class's, by version
 * @return array<string, array{0:list<array{0:string, 1:string, 2:?array, 3:bool, 4:bool, 5:bool}>, 1:string}>
 */
function completeSignatures(array $declared, bool $newInPhp8, array $constants): array
{
    $firstPhp8 = array_find_key($declared, static fn(array $signature, string|int $version): bool => version_compare((string) $version, '8.0', '>='));
    foreach ($declared as $version => [$own]) {
        if ($firstPhp8 !== null && !$newInPhp8 && version_compare((string) $version, '8.0', '<')) {
            array_push($declared[$version][0], ...array_slice($declared[$firstPhp8][0], count($own)));
        }
    }
    $out = [];
    $later = $declared;
    foreach ($declared as $version => [$own, $return]) {
        unset($later[$version]);
        $params = $own;
        foreach ($later as [$laterParams, $laterReturn]) {
            $return = $return === '' ? $laterReturn : $return;
            foreach ($params as $at => $param) {
                $same = $laterParams[$at] ?? null;
                if ($same === null) {
                    continue;
                }
                $params[$at][1] = $param[1] === '' ? $same[1] : $param[1];
                $params[$at][2] = $param[5] ? $param[2] ?? $same[2] : $param[2];
            }
        }
        foreach ($params as $at => [, , $default]) {
            if (isset($default['constant'], $default['value']) && !isset($constants[$version][$default['constant']])) {
                $params[$at][2] = ['value' => $default['value']];
            }
        }
        $out[$version] = [$params, $return];
    }
    return $out;
}

/**
 * The signatures methods had before the one the class table keeps, their
 * newest: one per run of versions with the same signature, with the version
 * that changed it.
 *
 * @param list<array{version:string, classes:array<string, array>, constants:list<string>}> $dumps sorted by version
 */
function generateGoMethodSignatures(array $dumps): string
{
    $declared = [];
    $constants = [];
    foreach ($dumps as $dump) {
        $constants[$dump['version']] = ($constants[$dump['version']] ?? []) + array_fill_keys($dump['constants'], true);
        foreach ($dump['classes'] as $class => $entry) {
            foreach ($entry['methods'] as $method => [, , , , $params, $return]) {
                $declared[$class . '::' . $method][$dump['version']] ??= [$params, $return];
            }
        }
    }
    ksort($declared, SORT_STRING);

    $newInPhp8 = methodsWithNewParamsInPhp8();
    $lines = [];
    foreach ($declared as $method => $byVersion) {
        $layers = [];
        $previous = null;
        foreach (completeSignatures($byVersion, isset($newInPhp8[$method]), $constants) as $version => [$params, $return]) {
            $signature = [
                'Params' => $params === [] ? null : '[]builtinParam{' . implode(', ', array_map('renderGoParam', $params)) . '}',
                'ReturnType' => goStringOrNull($return),
            ];
            if ($previous !== null && $signature !== $previous) {
                $layers[] = renderGoStruct(['Until' => renderGoString((string) $version), ...$previous]);
            }
            $previous = $signature;
        }
        if ($layers !== []) {
            $lines[] = "\t" . renderGoStruct(['Method' => renderGoString($method), 'Layers' => '[]builtinMethodSignature{' . implode(', ', $layers) . '}']) . ',';
        }
    }

    $versions = implode(', ', array_unique(array_column($dumps, 'version')));

    return implode("\n", [
        'package symbols',
        '',
        '// Code generated from PHP runtime builtin symbols; DO NOT EDIT.',
        "// Generated by scripts/generate-builtins.php method-signatures from reflection of PHP {$versions}.",
        '',
        'var generatedBuiltinMethodSignatures = []builtinMethodSignatures{',
        ...$lines,
        '}',
        '',
    ]);
}

return [
    'name' => 'method-signatures',
    'usage' => 'php scripts/generate-builtins.php method-signatures --php=COMMANDS [--extensions-php=COMMANDS] [--output=PATH]',
    'help' => '  method-signatures
                Run the same builds as classes mode and emit the Go table of
                the signatures PHP\'s built-in methods had before their newest
                one, which the class table keeps, with the version that
                changed each. A type or default value a build doesn\'t declare
                comes from the oldest later build that does. PECL builds are
                left out, as their signatures follow the extension\'s release.
                Output defaults to
                internal/symbols/builtin_method_signatures_generated.go.
',
    'run' => static function (array $options): void {
        if ($options['php'] === '' || $options['pecl-php'] !== '') {
            fwrite(STDERR, "Method-signatures mode needs PHP's default builds (--php) and takes no PECL builds.\n");
            exit(1);
        }
        $dumps = array_merge(
            runPhpDumps($options['php'], classLikeDumpCode()),
            runPhpDumps($options['extensions-php'], classLikeDumpCode())
        );
        usort($dumps, static fn(array $a, array $b): int => version_compare($a['version'], $b['version']));
        writeOutput(generateGoMethodSignatures($dumps), $options['output'] ?? dirname(__DIR__, 2) . '/internal/symbols/builtin_method_signatures_generated.go');
    },
];
