import fs from 'node:fs';
import { join as joinPath } from "node:path";
import * as util from './util';
import type { Opts } from './opts';
import './side-effect';
export { helper } from './helper';
export * from './all';
const legacy = require('./legacy');

/** MAX caps the sessions of one user. */
export const MAX = 8;
let counter = 0, other = 1;
const internal = 'x';
export let state: string;
var old = 1;

/** Adds two numbers. */
export function add(a: number, b: number): number {
  return a + b;
}

function hidden(): void {}
export default function main() {}
export const arrow = async (x: number): Promise<void> => {
  await run(x);
};
const local = function named() {};

/**
 * Store keeps the sessions.
 */
@Injectable()
export class Store<T> extends Base implements Disposable {
  static readonly kind = 'store';
  private cache: Map<string, T> = new Map();
  name?: string;
  #secret = 1;
  declare ghost: number;
  constructor(private readonly db: Db) {
    super();
  }
  /** Gets a session. */
  @log
  get(key: string): T | undefined {
    return this.cache.get(key);
  }
  static create(): Store<unknown> {
    return new Store(null as any);
  }
  async *iter() {}
  get size(): number { return 1; }
  private touch = (k: string) => {};
  overloaded(a: string): void;
  overloaded(a: number): void;
  overloaded(a: any) {}
}

abstract class Shape {
  abstract area(): number;
  abstract name: string;
}

export interface Session<T = any> {
  id: string;
  ttl?: number;
  close(): void;
  readonly [key: string]: unknown;
  (x: number): string;
}

export type Alias = Record<string, number>;
type Hidden = string | number;

export enum Color {
  Red,
  Green = 'g',
}
const enum Flags {
  A = 1,
  B = A << 1,
}

/** Util groups helpers. */
export namespace Util {
  export function inner() {}
}
declare module 'foo' {
  export function decl(): void;
}
module Legacy {}
declare function ambient(x: number): void;
export declare const amb: number;
function overload(a: string): void;
function overload(a: number): void;
function overload(a: any) {}

export { hidden as renamed, local };
exports.foo = function () {};
const obj = { m() {}, p: () => {} };
add(1, 2);
util.run();
new Store(db);
