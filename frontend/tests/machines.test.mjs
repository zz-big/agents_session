import assert from 'node:assert/strict';
import { test } from 'node:test';
import { knownMachine } from '../src/features/remote/machines.ts';

test('a chosen machine holds until the list is known and falls back to this machine once it is removed', () => {
  assert.equal(knownMachine(null, 'asx-studio'), 'asx-studio');
  assert.equal(knownMachine(['asx-studio'], 'asx-studio'), 'asx-studio');
  assert.equal(knownMachine(['asx-imac'], 'asx-studio'), '');
  assert.equal(knownMachine([], ''), '');
});
