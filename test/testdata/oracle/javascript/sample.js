import { readFileSync } from "node:fs";
const path = require("node:path");

export const DEFAULT_LIMIT = 50;

/** A repository of named entities. */
export class Repository {
  items = new Map();

  constructor(label) {
    this.label = label;
  }

  /** Adds an item after validation. */
  add(item) {
    if (!this.validate(item)) {
      throw new Error(`invalid ${this.label}`);
    }
    this.items.set(item.id, item);
  }

  validate(item) {
    return item.name.length > 0;
  }

  get size() {
    return this.items.size;
  }
}

export class UserRepository extends Repository {
  static create() {
    return new UserRepository("user");
  }
}

/** Loads users from a JSON file. */
export function loadUsers(file) {
  const raw = readFileSync(path.resolve(file), "utf8");
  return JSON.parse(raw);
}

function* ids(items) {
  for (const item of items) yield item.id;
}

const double = (n) => n * 2;

var clamp = function (n, max) {
  return Math.min(double(n), max);
};

const handlers = {
  onLoad: () => ids([]),
  onSave: function () {
    return loadUsers("users.json");
  },
};

module.exports.helper = (value) => clamp(value, DEFAULT_LIMIT);

const repo = UserRepository.create();
repo.add({ id: 1, name: "ada" });
export const ready = new Repository("ready");
