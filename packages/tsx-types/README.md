# @egoist/mygo-tsx-types

TypeScript declarations for MyGo TSX native UI applications (`mygo/ui`, `mygo/app`, `mygo/go`, and JSX).

## Usage

Install as a dev dependency:

```sh
bun add -d @egoist/mygo-tsx-types
```

Add it to `tsconfig.json`:

```json
{
  "compilerOptions": {
    "jsx": "preserve",
    "types": ["@egoist/mygo-tsx-types"]
  }
}
```

Run `mygo generate` (or `mygo dev`) to generate app-specific `"mygo/go"` declarations for your bound Go services, functions, and signals in `app/mygo.d.ts`.
