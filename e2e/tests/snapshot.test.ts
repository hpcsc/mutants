import { spawnSync } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  elixirRepository,
  goRepository,
  pythonRepository,
  type ReportedMutant,
  runMutants,
  scratchDir,
  typescriptRepository,
  writeFiles,
} from '../testUtils'

const goShop = `package shop

import (
	"errors"
	"fmt"
	"time"
)

type Totals struct {
	Paid, Owed int
}

type Order struct {
	ID    string
	Total int
}

type event struct{}

func (e *event) Str(key, value string) *event { return e }
func (e *event) Msg(message string)            {}

func logger() *event { return &event{} }

var errEmpty = errors.New("empty order")

func Discount(total int) int {
	if total >= 100 {
		return 10
	}
	return 0
}

func Price(order Order) int {
	return order.Total - Discount(order.Total)
}

func Late(now, due time.Time) bool {
	return now.After(due)
}

func Allowed(paid, owner, admin bool) bool {
	return paid && (owner || !admin)
}

func Sum(items []int) int {
	sum := 0
	for _, item := range items {
		sum += item * 2
	}
	return sum
}

func Count(items []int) int {
	count := 0
	for i := 0; i < len(items); i++ {
		count++
	}
	return count
}

func Summarise(paid, owed int) Totals {
	return Totals{Paid: paid, Owed: owed}
}

func Load(id string) (Order, error) {
	if id == "" {
		logger().Str("id", id).Msg("load " + id)
		return Order{}, errEmpty
	}
	return Order{ID: id, Total: 100 - 1}, nil
}

func Save(order *Order, total int) error {
	if total < 0 {
		return fmt.Errorf("save %s: %w", order.ID, errEmpty)
	} else {
		order.Total = total
	}
	return nil
}

func Kind(n int) string {
	switch {
	case n%2 == 0:
		return "even"
	default:
		return "odd"
	}
}

func Close(done chan struct{}) {
	close(done)
}

func Shout(text string, times int) string {
	for i := 0; i < times; i += 1 {
		text += "!"
	}
	return text
}

var labels = map[string]string{
	"even": "Even",
	"odd":  "",
}

func Larger(a, b int) int {
	return max(a, b)
}

type Parity string

const (
	Even Parity = "even"
	Odd  Parity = "odd"
)

var names = map[Parity]string{
	Even: "Even",
	Odd:  "",
}
`

const pythonShop = `import logging
import sys
from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from collections.abc import Sequence

log = logging.getLogger(__name__)


class Totals:
    def __init__(self, paid: int, owed: int):
        self.paid = paid
        self.owed = owed


def discount(total: int) -> int:
    if total >= 100:
        return 10
    return 0


def price(order: dict) -> int:
    return order["total"] - discount(order["total"])


def allowed(paid: bool, owner: bool, admin: bool) -> bool:
    return paid and (owner or not admin)


def total(items: "Sequence[int]") -> int:
    s = 0
    for item in items:
        s += item * 2
    return s


def summarise(paid: int, owed: int) -> Totals:
    return Totals(paid=paid, owed=owed)


def load(key: str | None) -> dict:
    if key is None:
        log.info("no key %s", key)
        raise ValueError("no key")
    elif key in ("a", "b"):
        return {}
    else:
        return {"key": key}


def parse(text: str) -> int:
    try:
        return int(text)
    except ValueError as err:
        raise KeyError(text) from err


def kind(n: int) -> str:
    match n % 2:
        case 0:
            return "even"
        case m if m > 1:
            return "big"
        case _:
            return "odd"


def close(client) -> None:
    client.close()


def stamp() -> str:
    if sys.version_info >= (3, 14):
        return "new"
    return "old"


def tagged(name: str) -> bool:
    return name.startswith("#")
`

const elixirShop = `defmodule Shop.Order do
  require Logger

  defstruct [:id, total: 0]

  @limit 100

  @spec discount(integer) :: integer
  def discount(total) do
    if total >= @limit do
      10
    else
      0
    end
  end

  def price(order), do: order.total - discount(order.total)

  def allowed?(paid, owner, admin), do: paid and (owner or not admin)

  def total(items) do
    Enum.reduce(items, 0, fn item, sum -> sum + item * 2 end)
  end

  def summarise(paid, owed), do: %{paid: paid, owed: owed}

  def load(nil) do
    Logger.info("no key")
    raise ArgumentError, "no key"
  end

  def load(key) when key in ["a", "b"], do: %{}
  def load(key), do: %{key: key}

  def parse(text) do
    String.to_integer(text)
  rescue
    _error -> reraise KeyError, [key: text], __STACKTRACE__
  end

  def kind(n) do
    case rem(n, 2) do
      0 -> "even"
      m when m > 1 -> "big"
      _ -> "odd"
    end
  end

  def close(client) do
    send(client, :close)
    :ok
  end

  def fetch(id) do
    case Map.fetch(%{1 => :a}, id) do
      {:ok, value} -> {:ok, value}
      :error -> {:error, :not_found}
    end
  end

  def count(items) do
    count = 0
    count = count + length(items)
    for item <- items, item > 0, do: item
    count
  end

  def notify(pid, ready) do
    if ready do
      send(pid, :ready)
    end
    if ready, do: send(pid, :done)
    :ok
  end

  def tagged(names), do: Enum.filter(names, fn name -> String.starts_with?(name, "#") end)
end
`

const typescriptShop = `export interface Line {
  price: number
  quantity: number
}

export type Kind = 'retail' | 'trade'

export const LIMIT = 100

export class Cart {
  lines: Line[] = []

  add(line: Line): void {
    if (line.quantity <= 0) {
      throw new Error('a line needs a quantity', { cause: line })
    }
    console.log('add', line.price + 1)
    this.lines.push(line)
  }

  total(): number {
    let sum = 0
    for (const line of this.lines) {
      sum += line.price * line.quantity
    }
    return sum
  }

  isEmpty(): boolean {
    return this.lines.length === 0
  }
}

export function discount(total: number, kind: Kind): number {
  if (total >= LIMIT && kind !== 'trade') {
    return 10
  } else if (total > 50 || kind === 'trade') {
    return 5
  }
  return 0
}

export async function label(name: string): Promise<string> {
  const trimmed = name.trimStart().toUpperCase()
  return trimmed.startsWith('VIP') ? trimmed : \`\${trimmed}!\`
}

export function summary(cart: Cart): { count: number; empty: boolean } {
  return { count: cart.lines.length, empty: cart.isEmpty() }
}

export function rank(scores: number[]): number {
  const best = Math.max(...scores)
  let position = 0
  while (position < scores.length) {
    if (!(scores[position] < best)) {
      break
    }
    position++
  }
  switch (position) {
    case 0:
      return -1
    default:
      return position
  }
}
`

const javascriptFormat = `export function cents(amount) {
  return Math.round(amount * 100)
}

export const defaults = { currency: 'AUD', digits: 2 }

export function money(amount, options = defaults) {
  if (!options.currency) {
    throw new Error('no currency')
  }
  return options.currency + ' ' + (amount / 100).toFixed(options.digits)
}
`

const allOperators = ['--operators=+ARGUMENT_EMPTY,+ERROR_CAUSE_REMOVE,+CONDITION_TRUE']

function listing(mutants: ReportedMutant[]): string {
  return mutants
    .map((m) => {
      const inside = m.inside ? ` inside ${m.inside}` : ''
      return `${m.id} ${m.line}:${m.column} ${m.status}${inside}\n  ${JSON.stringify(m.original)} -> ${JSON.stringify(m.replacement)}\n`
    })
    .join('')
}

function typeErrors(source: string, mutants: ReportedMutant[]): string[] {
  const dir = scratchDir()
  const lines = source.split('\n')
  const files = mutants.map((m, index) => {
    const offset = lines.slice(0, m.line - 1).join('\n').length + (m.line > 1 ? 1 : 0) + m.column - 1
    expect(source.slice(offset, offset + m.original.length)).toBe(m.original)
    const file = join(dir, `mutant${index}.ts`)
    writeFileSync(file, source.slice(0, offset) + m.replacement + source.slice(offset + m.original.length))
    return file
  })
  const tsc = resolve(import.meta.dirname, '../node_modules/.bin/tsc')
  const checked = spawnSync(tsc, ['--noEmit', '--strict', '--target', 'es2022', '--lib', 'es2022,dom', ...files], { cwd: dir, encoding: 'utf8' })
  expect(checked.error).toBeUndefined()
  const errors = checked.stdout.split('\n').filter((line) => line.includes('error TS'))
  if (errors.length === 0) {
    expect(checked.status, checked.stderr).toBe(0)
  }
  return errors.map((line) => {
    const index = /mutant(\d+)\.ts/.exec(line)?.[1]
    return `${index === undefined ? 'tsc' : mutants[Number(index)].id}: ${line.replace(/^.*?error /, 'error ')}`
  })
}

describe('the mutants of a project with no tests, with each operator', () => {
  it('in Go are the ones in the stored list', async () => {
    const dir = goRepository()
    writeFiles(dir, { 'shop/shop.go': goShop })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', ...allOperators])

    await expect(listing(mutants)).toMatchFileSnapshot('./__snapshots__/go-mutants.txt')
  })

  it('in Python are the ones in the stored list', async () => {
    const dir = pythonRepository()
    writeFiles(dir, { 'shop/order.py': pythonShop })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', ...allOperators])

    await expect(listing(mutants)).toMatchFileSnapshot('./__snapshots__/python-mutants.txt')
  })

  it('in Elixir are the ones in the stored list', async () => {
    const dir = elixirRepository()
    writeFiles(dir, { 'lib/shop/order.ex': elixirShop })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', ...allOperators])

    await expect(listing(mutants)).toMatchFileSnapshot('./__snapshots__/elixir-mutants.txt')
  })

  it('in TypeScript and JavaScript are the ones in the stored list, and each mutant of the TypeScript file passes tsc --strict', async () => {
    const dir = typescriptRepository({ 'package.json': '{"private": true}\n' })
    writeFiles(dir, { 'src/shop.ts': typescriptShop, 'src/format.js': javascriptFormat })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', ...allOperators])

    await expect(listing(mutants)).toMatchFileSnapshot('./__snapshots__/typescript-mutants.txt')
    expect(typeErrors(typescriptShop, mutants.filter((m) => m.file === 'src/shop.ts'))).toEqual([])
  })
})
