# Contributing to Orbitale

Thanks for helping. Issues and pull requests are welcome; for anything
larger than a fix, open an issue first so we can agree on the approach.

See the README for how to run the server, the agent and the UI locally.
Before sending a change, run:

```sh
go vet ./... && go test ./...
cd web && npm run typecheck && npm run build
```

## Issues, versions and releases

- Bugs and ideas are tracked as issues on the Forgejo repository. A commit
  that fixes one says so in its message (`Fixes #12`), so the issue closes
  when it reaches `master`.
- Versions follow [Semantic Versioning](https://semver.org/). Before 1.0, a
  new feature bumps the minor version (0.2.0) and a fix bumps the patch
  version (0.1.1).
- Every change worth telling users goes under `[Unreleased]` in
  [CHANGELOG.md](CHANGELOG.md). A release moves those lines under the new
  version, updates `version` in `web/package.json` and
  `web/package-lock.json`, updates the release badge and the "Latest
  release" row in both READMEs, commits, tags `vX.Y.Z` (annotated) and pushes
  both at once:

  ```sh
  git push --atomic origin master vX.Y.Z
  ```

  CI runs only for `master` (tag pushes start no run). That run finds the
  `vX.Y.Z` tag on its commit and publishes the image as `:X.Y.Z`, `:X.Y`,
  `:latest` and the commit hash, so a release builds once. Push the tag
  together with `master`: a tag pushed later builds nothing.

## Translations

The UI is translated with plain TypeScript files in
[`web/src/i18n/locales`](web/src/i18n/locales). English (`en.ts`) is the
source: every text exists there first, and a key missing from another
language falls back to English at runtime.

To add a language, for example German:

1. Copy `en.ts` to `de.ts` and translate the values. Keep the keys and the
   `{placeholders}` exactly as they are.
2. Type the object as `Messages`, like `it.ts` does. The type check then
   fails if a key is missing or misspelled:
   ```ts
   import type { Messages } from "../types";
   const de: Messages = { /* … */ };
   export default de;
   ```
3. Register it in [`web/src/i18n/index.tsx`](web/src/i18n/index.tsx):
   ```ts
   import de from "./locales/de";
   // …
   { code: "de", name: "Deutsch", messages: de },
   ```
   `code` is the ISO 639-1 language code; `name` is written in the
   language itself.
4. Run `npm run typecheck` in `web/`.

Plurals are objects keyed by the
[CLDR plural categories](https://cldr.unicode.org/index/cldr-spec/plural-rules)
of your language (`zero`, `one`, `two`, `few`, `many`, `other`); `other` is
always required. Numbers, dates and units are formatted by the browser for
the chosen language, so they need no translation.

The language follows the browser by default and can be changed under
Settings; the choice is saved in that browser.

## AI-assisted contributions

Orbitale itself is built with AI coding assistants, and contributions made
with them are welcome on the same terms as any other:

- You understand the change and can explain it in review.
- You ran the checks above and tried the change yourself, on a real service
  when it touches an integration.
- The pull request says that AI helped and which parts it wrote.
- Don't send changes you haven't read, and don't let a tool open issues or
  pull requests on its own.

## License

By contributing you agree that your contribution is licensed under the
[AGPL-3.0](LICENSE), like the rest of the project.
