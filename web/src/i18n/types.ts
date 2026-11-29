import type en from "./locales/en";

/** Plural forms keyed by Intl.PluralRules category; "other" is required. */
export type Plural = { other: string } & Partial<Record<"zero" | "one" | "two" | "few" | "many", string>>;

type Widen<T> = T extends string ? string : T extends { other: string } ? Plural : { [K in keyof T]: Widen<T[K]> };

/**
 * The shape every translation must match. Shipped locales are typed with it,
 * so a missing or misspelled key fails the type check.
 */
export type Messages = Widen<typeof en>;

type Leaves<T, P extends string = ""> = {
  [K in keyof T & string]: T[K] extends string | Plural
    ? `${P}${K}`
    : Leaves<T[K], `${P}${K}.`>;
}[keyof T & string];

/** Every translatable key as a dotted path, e.g. "nav.hosts". */
export type MessageKey = Leaves<Messages>;
