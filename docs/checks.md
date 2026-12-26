# Checks

Tusk PHP's built-in checks catch mistakes as you type, without running PHPStan or any
other tool. Most look at the file you're editing and answer in a few milliseconds; the
ones that need types or your Eloquent models run when you save.

They fall into seven groups:

- **Code PHP won't run**: syntax errors, and code that parses but that PHP refuses to compile.
- **Names that don't exist**: classes, functions, methods and properties nobody defines, and
  built-ins your PHP version or extensions don't have.
- **Variables and calls**: undefined and unused variables, wrong argument counts, ignored results.
- **Dead code and cleanup**: unused imports and private members, unreachable code, redundant
  types, deprecated functions.
- **Laravel**: columns, relations, validation rules, Gate abilities and middleware that don't exist.
- **Symfony**: Messenger messages no handler takes.
- **Blade**: unclosed directives, and views and components that don't exist.
- **Livewire**: `wire:` attributes that call a method or bind a property the component doesn't have or doesn't let the page use, and `<livewire:…>` components that don't exist.

Each check has a code. Use it to change the check's severity, turn it off or ignore one
finding; see [Diagnostics](diagnostics.md). A check that can't be sure stays quiet: a
missing warning costs less than a false one.

## Code PHP won't run

### `syntax-error`

Code that doesn't parse. *Error.*

```php
// Reported: missing semicolon
function total(array $items) {
    return array_sum($items)
}
```

```php
// Fine
function total(array $items) {
    return array_sum($items);
}
```

### `compile-error`

Code that parses but that PHP refuses to compile on your project's PHP version, with
PHP's own message: nested ternaries without parentheses, `$a{0}`, `(unset)`, `break`
outside a loop, assigning to `$this`, duplicate parameters or members, `return;` in a
typed function, a `readonly` property without a type, `?void`, `int|mixed`, `self`
outside a class, a promoted parameter outside a constructor, a property hook without a
body, `f() = 1`, `isset(f())`, `try` without `catch` or `finally`, a variable or a call in a
constant or a default value, `int|int`, a class named `self`, `__get()` without its
parameter and the like. In Blade, `@break(2)` and `@continue` are checked as Laravel
compiles them. *Error.*

```php
// Reported: PHP 8 refuses unparenthesized nested ternaries
return $n > 0 ? 'positive' : $n < 0 ? 'negative' : 'zero';
```

```php
// Fine
return $n > 0 ? 'positive' : ($n < 0 ? 'negative' : 'zero');
```

### `abstract-in-concrete`

An abstract method in a class that isn't declared abstract. *Error.*

```php
// Reported
class Report {
    abstract public function render(): string;
}
```

```php
// Fine
abstract class Report {
    abstract public function render(): string;
}
```

### `invalid-override`

A method marked `#[\Override]` that doesn't override anything. *Error.*

```php
// Reported: the parent has handle(), not hadle()
class Child extends Base {
    #[\Override]
    public function hadle(): void {}
}
```

```php
// Fine
class Child extends Base {
    #[\Override]
    public function handle(): void {}
}
```

### `unknown-named-argument`

A named argument the function, method or constructor has no parameter for, which PHP
throws on. *Error.*

```php
// Reported
area(width: 3, heigth: 4);
```

```php
// Fine
area(width: 3, height: 4);
```

## Names that don't exist

These wait until the project is indexed, so they never flag a class that's only still loading.

### `unknown-class`

A class, interface, trait or enum that isn't defined in the project, its Composer
dependencies or PHP. *Warning.*

```php
// Reported
$date = new DateTimeImmutabel('now');
```

```php
// Fine
$date = new DateTimeImmutable('now');
```

### `unknown-function`

A function that isn't defined anywhere. *Warning.*

```php
// Reported
$parts = str_splitt('abc');
```

```php
// Fine
$parts = str_split('abc');
```

### `unknown-member`

A method, property or constant that the receiver's class doesn't have. *Warning.*

```php
// Reported
(new DateTimeImmutable())->formatt('Y-m-d');
```

```php
// Fine
(new DateTimeImmutable())->format('Y-m-d');
```

### `builtin-unavailable`

A PHP function, class or constant that exists, but not in your project's PHP version
(from `composer.json`) or installed extensions. Uses behind `function_exists()`, a
version check or a polyfill aren't reported. *Warning.* One of PHP's own attributes is only
a *Hint*, as PHP ignores an attribute it doesn't have yet.

```php
// Reported when composer.json requires "php": "^8.4": clamp() is new in PHP 8.6
$value = clamp($input, 0, 10);
```

```php
// Fine
$value = max(0, min($input, 10));
```

It can also report calls to a method of one of PHP's own classes with arguments that
only a newer PHP version takes. This is off by default; turn it on in `.tusk-php.json`:

```json
{
  "checks": {
    "builtin-unavailable": { "signatureDeltas": true }
  }
}
```

```php
// Reported when composer.json requires "php": "^8.0": execute() takes parameters since PHP 8.1
$statement->execute([$id]);
```

```php
// Fine
$statement->bind_param('i', $id);
$statement->execute();
```

It compares how many arguments a call passes and, from PHP 8.0 on, the names of its named
arguments, never their types. It skips calls that unpack arguments, calls on a value of
unknown type, methods your class overrides, and every call in a file that checks PHP's
version; a `method_exists()` check doesn't count, as it says nothing about arguments.
Functions aren't covered, nor are the classes of `intl`, `zip`, `soap`, `xsl`, `tidy`,
`snmp` and `ffi`.

## Variables and calls

### `undefined-variable`

A variable used before it's assigned. *Warning.*

```php
// Reported
function greet(string $name): string {
    return 'Hello, ' . $nmae;
}
```

```php
// Fine
function greet(string $name): string {
    return 'Hello, ' . $name;
}
```

### `unused-variable`

A variable that a function, method or closure assigns and never reads. *Hint.*

```php
// Reported: $currency is never read
function price(int $cents): string {
    $currency = 'EUR';
    return number_format($cents / 100, 2);
}
```

```php
// Fine
function price(int $cents): string {
    $currency = 'EUR';
    return number_format($cents / 100, 2) . " $currency";
}
```

```php
// Fine: the file that includes this one can read $settings
$settings = ['currency' => 'EUR'];
```

Not reported:

- variables assigned at the top level of a file, also inside an `if`, a loop, a
  `try` or a namespace block there. A file that `include`s it can read them;
- parameters, `foreach` and `catch` variables, and variables set by `list()` or
  `[…] =`;
- names that start with an underscore, such as `$_unused`;
- variables bound by reference, or declared with `global` or `static`;
- functions that reach their variables by name, as with `compact()`,
  `extract()`, `$$name` or `include`;
- Blade views.

### `argument-count-mismatch`

A call with too few or too many arguments. *Warning.*

```php
// Reported
function area(int $width, int $height): int { return $width * $height; }
area(3);
```

```php
// Fine
area(3, 4);
```

### `unused-result`

A call to something marked `#[\NoDiscard]` whose result is thrown away. *Warning.*

```php
// Reported
#[\NoDiscard]
function save(array $row): bool { /* ... */ }

save($row);
```

```php
// Fine: use the result, or cast to (void) to drop it on purpose
if (!save($row)) {
    throw new RuntimeException('Not saved');
}
(void) save($draft);
```

## Dead code and cleanup

### `unused-import`

A `use` statement nothing in the file uses. *Hint.* Organize Imports removes it.

```php
// Reported: DateTimeZone is never used
use DateTimeImmutable;
use DateTimeZone;

function now(): DateTimeImmutable { return new DateTimeImmutable(); }
```

```php
// Fine
use DateTimeImmutable;

function now(): DateTimeImmutable { return new DateTimeImmutable(); }
```

### `unused-private-method`, `unused-private-property`, `unused-private-constant`

A private method nothing calls (*Info*), or a private property or constant nothing reads (*Hint*).

```php
// Reported: PREFIX, $retries and legacyNumber() are never used
final class Invoice {
    private const PREFIX = 'INV-';
    private int $retries = 0;

    public function number(int $id): string { return (string) $id; }

    private function legacyNumber(int $id): string { return 'OLD' . $id; }
}
```

```php
// Fine
final class Invoice {
    private const PREFIX = 'INV-';

    public function number(int $id): string { return self::PREFIX . $this->pad($id); }

    private function pad(int $id): string { return str_pad((string) $id, 6, '0', STR_PAD_LEFT); }
}
```

### `unreachable-code`

Code after a `return`, `throw`, `exit` and the like. *Warning.*

```php
// Reported
function find(array $rows, int $id): ?array {
    return $rows[$id] ?? null;
    echo 'not found';
}
```

```php
// Fine
function find(array $rows, int $id): ?array {
    return $rows[$id] ?? null;
}
```

### `redundant-union-member`

A class in a union type beside one it extends. Members PHP refuses, such as `int|int` or
`iterable|array`, are reported by `compile-error`. *Info.*

```php
// Reported: Exception already covers RuntimeException
function describe(Exception|RuntimeException $e): string { /* ... */ }
```

```php
// Fine
function describe(Exception $e): string { /* ... */ }
```

### `redundant-nullsafe`

`?->` on a value that can't be null. *Info, on save.*

```php
// Reported: $date can't be null
function year(DateTimeImmutable $date): string {
    return $date?->format('Y');
}
```

```php
// Fine
function year(?DateTimeImmutable $date): ?string {
    return $date?->format('Y');
}
```

### `deprecated`

Use of a function, method, constant, argument or construct deprecated in your PHP
version, or of anything marked `#[\Deprecated]`. *Warning.*

```php
// Reported on PHP 8.2 and later
$text = utf8_encode($latin1);
```

```php
// Fine
$text = mb_convert_encoding($latin1, 'UTF-8', 'ISO-8859-1');
```

## Laravel

These run on save. Each stays quiet when the name could come from somewhere the server
can't read, such as a package's service provider or a name built at run time.

### `unknown-column`

An Eloquent query naming a column the model doesn't have. Aliases of the query's own
select list, such as `count(*) as total`, are columns too; a query that joins another
table or whose select list can't be read isn't checked. *Warning.*

```php
// Reported
Product::where('prise', '<', 10)->get();
```

```php
// Fine
Product::where('price', '<', 10)->get();
```

### `unknown-relation`

An Eloquent query naming a relation the model doesn't have. *Warning.*

```php
// Reported
Product::query()->with('categroy')->get();
```

```php
// Fine
Product::query()->with('category')->get();
```

### `unknown-validation-rule`

A validation rule name that neither Laravel nor your service providers define, in
`$request->validate()`, `Validator::make()` or a form request's `rules()`. *Warning.*

```php
// Reported
$request->validate(['email' => 'requierd|email']);
```

```php
// Fine
$request->validate(['email' => 'required|email']);
```

### `unknown-ability`

A Gate ability that no `Gate::define()`, `Gate::resource()` or policy defines, in
`Gate::allows()`, `$user->can()`, `@can` or `can:` middleware. *Warning.*

Nothing is reported while the app may have abilities its code doesn't name: with
`Gate::before()` or `Gate::after()`, an ability defined under a computed name, or a
package that registers its own. That includes `spatie/laravel-permission`,
`silber/bouncer` and `santigarcor/laratrust`: they answer any ability, checked against
a model or not, from permissions stored in the database, where the server doesn't look.

```php
// Reported
Gate::define('edit-product', fn (User $user) => $user->isAdmin());

if (Gate::allows('edti-product')) { /* ... */ }
```

```php
// Fine
Gate::define('edit-product', fn (User $user) => $user->isAdmin());

if (Gate::allows('edit-product')) { /* ... */ }
```

### `unknown-middleware`

A `->middleware()` or `withoutMiddleware()` name that is no alias or group from
`bootstrap/app.php`, the HTTP kernel or Laravel's defaults. Class names aren't checked. *Warning.*

```php
// Reported
Route::get('/admin', AdminController::class)->middleware('atuh');
```

```php
// Fine
Route::get('/admin', AdminController::class)->middleware('auth');
```

## Symfony

### `unhandled-message`

A message dispatched on a Messenger bus that no handler takes, which Messenger answers
with a `NoHandlerForMessageException`. Handlers are classes and methods with
`#[AsMessageHandler]`, classes implementing `MessageHandlerInterface`, and services tagged
`messenger.message_handler`; a handler of a message's parent class or interface counts.
It runs on save, and stays quiet when a message may be routed to a transport, when a bus
allows messages without handlers (`allow_no_handlers`), and when any handler's message
can't be read, such as a tag on an `_instanceof` rule. Only the app's own messages are
checked: a message declared in a dependency, or extending one, may have a handler a
bundle registers in its own code. *Warning.*

```php
// Reported: no handler takes SendInvoice
$bus->dispatch(new SendInvoice($order->id));
```

```php
// Fine
#[AsMessageHandler]
final class SendInvoiceHandler
{
    public function __invoke(SendInvoice $message): void { /* ... */ }
}

$bus->dispatch(new SendInvoice($order->id));
```

## Blade

### `unclosed-directive`

A block directive such as `@if` or `@foreach` with no matching `@end…`. *Error.*

```blade
{{-- Reported --}}
@if ($products->isEmpty())
    <p>No products yet.</p>
```

```blade
{{-- Fine --}}
@if ($products->isEmpty())
    <p>No products yet.</p>
@endif
```

### `unknown-view`

An `@include`, `@extends` or other view name that has no view file. *Warning.*

```blade
{{-- Reported --}}
@extends('layouts.ap')
```

```blade
{{-- Fine --}}
@extends('layouts.app')
```

### `unknown-component`

An `<x-…>` or `<livewire:…>` component, or one named by `@livewire('…')`, that the project and its
packages don't define. *Warning.*

```blade
{{-- Reported --}}
<x-app-logoo />
<livewire:conter />
```

```blade
{{-- Fine --}}
<x-app-logo />
<livewire:counter />
```

Components with a prefix (`<x-courier::badge>`, `<livewire:pages::settings>`) aren't checked. Livewire
components are checked with Livewire 3 and 4, and not at all when some could come from a place that
can't be read: a `Livewire::component($name, $class)` in a service provider, a class namespace outside
`App\`, or Volt.

## Livewire

The two checks below run only on a view that is surely one component's: its `render()`, its name or
the class in the same file says so, and no other class or view uses it. They stay quiet when the
component is abstract or extended, when one of its parents or traits can't be read, when it has a
`__call`, or a `__get` or `__set`, of its own, and when it is written with Volt's functions. A
`<livewire:…>` component that doesn't exist is reported by [`unknown-component`](#unknown-component).

### `invalid-wire-action`

A `wire:click`, `wire:submit` or other event attribute that calls a method the component doesn't
have, or one that is protected, private or static. *Warning.*

```php
class EditPost extends Component
{
    public string $title = '';

    #[Locked]
    public int $postId;

    public function save(): void { /* ... */ }
}
```

```blade
{{-- Reported --}}
<button wire:click="svae">Save</button>
```

```blade
{{-- Fine --}}
<button wire:click="save">Save</button>
<button wire:click="$refresh">Refresh</button>
```

Only plain calls are checked (`save`, `save(1), close()`), not other JavaScript. Names from an
`x-data` are left alone, whether it is in the view or in the template of a Blade component around
the element. When an `x-data` is built elsewhere (`x-data="menu()"`), or the component's template
can't be read, as for a class component, the names aren't known and the actions there aren't
checked.

### `invalid-wire-model`

A `wire:model` on a property the component doesn't have, or one that is protected, private,
static or `#[Locked]`. In a path into a form object, `form.title`, the form's property is checked
too. *Warning.*

```blade
{{-- Reported: no such property, and one the page can't change --}}
<input wire:model="titel">
<input wire:model="postId">
```

```blade
{{-- Fine --}}
<input wire:model.live="title">
```
