import fs from 'node:fs';
import { join as joinPath } from "node:path";
import * as util from './util.js';
import './side-effect.js';
export { helper } from './helper.js';
export * from './all.js';
const legacy = require('./legacy');

/** MAX caps the sessions of one user. */
export const MAX = 8;
let counter = 0, other = 1;
const internal = 'x';
export let state;
var old = 1;

/** Adds two numbers. */
export function add(a, b) {
  return a + b;
}

function hidden() {}
export default function main() {}
function* ids() {}
export const arrow = async (x) => {
  await run(x);
};
const local = function named() {};

/**
 * Store keeps the sessions.
 */
@Injectable()
export class Store extends Base {
  static kind = 'store';
  cache = new Map();
  #secret = 1;
  constructor(db) {
    super();
  }
  /** Gets a session. */
  @log
  get(key) {
    return this.cache.get(key);
  }
  static create() {
    return new Store(null);
  }
  async *iter() {}
  get size() { return 1; }
  touch = (k) => {};
  #reset() {}
}

class Plain {}

export { hidden as renamed, local };
exports.foo = function () {};
Store.prototype.extra = () => {};
const obj = { m() {}, p: () => {} };
const App = () => <div onClick={handle()} />;
add(1, 2);
util.run();
new Store(db);
