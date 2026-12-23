# PHP support

Back to the [README](../README.md).

## Versions

Tusk PHP indexes PHP 7.4 through 8.6. It picks the version from your Composer platform, `.tusk-php.json` or your local `php`, and defaults to 8.6.

| Version | Understood |
|---|---|
| **7.4** | typed properties, arrow functions, numeric separators, `??=`, array spread |
| **8.0** | union types, named arguments, `match`, `?->`, `static` / `mixed`, constructor promotion, attributes, `throw` expressions |
| **8.1** | intersection types, first-class callables, `never`, fibers, enums and their methods, `readonly` properties, `new` in initializers |
| **8.2** | `readonly` classes, `true` / `false` / `null` types, DNF types, constants in traits |
| **8.3** | `json_validate()`, typed class constants, `#[\Override]`, dynamic constant fetch |
| **8.4** | property hooks, asymmetric visibility, `new` without parentheses, `#[\Deprecated]`, `array_find()` and friends, lazy objects |
| **8.5** | pipe operator `\|>`, `#[\NoDiscard]`, `clone` with |
| **8.6** | partial function application (`f(?, 1)`, `f('x', ...)`), parameter doc comments, `readonly` property defaults, `#[\Override]` on constants and enum cases, `clamp()`, `SortDirection`, `Time\Duration`, stream errors, the polling API and the 8.6 deprecations |

Every entry is checked through the running server by [`php_versions_test.go`](../internal/lsp/php_versions_test.go), so it means completion, hover, go-to-definition and diagnostics see the feature, not just that it parses.

## Generics and PHPDoc types

PHPDoc generics are read the way [PHPStan](https://phpstan.org/blog/generics-in-php-using-phpdocs) defines them: `@template` on classes, methods and functions (bound from arguments, `class-string<T>`, constructors and closures, with bounds and defaults), `@extends` / `@implements` / `@use` through every level, `list<T>`, `iterable<K, V>`, generators, array and object shapes, `key-of` / `value-of`, callable signatures, conditional return types decided by the arguments, generic `@mixin`, and narrowing with `@phpstan-assert`, `@param-out` and `@phpstan-self-out`. `instanceof`, strict comparisons, truthiness, `isset()`, `empty()` and `is_string()`, `is_array()`, `is_null()` and the other type-checking functions narrow a variable where they hold and after an early return. They narrow `$this->prop`, `$var->prop`, `self::$prop` and `static::$prop` too, until the property is assigned or something is called on its object or on `$this`. A variable given several values has the type of those that can reach the read: not one from a branch that returned or threw, nor the one before a `switch` that assigns in every case. `@phpstan-` and `@psalm-` tags win over plain ones, and `@phpstan-type` / `@psalm-type` aliases resolve. In a [Pest](https://pestphp.com) test, `$this` is the test case and traits that `uses()` or `pest()->extend()` bind to it, in the test file or in `tests/Pest.php`. Hover, completion and diagnostics all see the same types; [`generics_test.go`](../internal/lsp/generics_test.go) checks each of these through the running server.
