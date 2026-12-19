# Writes to standard output the Typst markup of a grouped report with N rows (argument 1), in the form tests/make
# writes tests/sources/typst/grouped.typ: a page header and column header, a footer "Page n of m", groups of 50 rows,
# each with a sticky header and a subtotal kept with its last row, and a grand total. The rows are those of
# behaviour_test.go TestBoundedMemory: group i / 50, amount (i % 1000).(i % 100), in hundredths here.
import sys

n = int(sys.argv[1])
cell = 'box(width: {w}mm, inset: (x: 1mm, top: 1mm + 0.01636em), align({a})[{t}])'


def place(x, w, a, t):
    return f'#place(dx: {x}mm, ' + cell.format(w=w, a=a, t=t) + ')'


print('#set page(width: 148mm, height: 210mm, margin: (top: 32mm, bottom: 23mm, x: 15mm), header-ascent: 0pt, footer-descent: 0pt,')
print('  header: block(height: 17mm, spacing: 0pt)[#block(height: 10mm, spacing: 0pt)[#place(top + left)[Grouped report]]'
      '#block(height: 7mm, spacing: 0pt)[' + place(0, 40, 'left', 'Group') + place(40, 30, 'right', 'Amount') + ']],')
print('  footer: block(height: 8mm, width: 100%, spacing: 0pt, inset: (top: 2mm))[#align(center)[Page #context counter(page).display() of #context counter(page).final().first()]])')
print('#set text(font: "Liberation Sans", size: 9pt, top-edge: 0.9053em, bottom-edge: -0.2119em)')
print('#set par(leading: 0.0327em, spacing: 0pt)')
print('#set block(spacing: 0pt)')
total = 0
def cents(i):
    return (i % 1000) * 100 + i % 100


def money(c):
    return f'{c // 100}.{c % 100:02d}'


for g in range((n + 49) // 50):
    rows = range(g * 50, min(n, g * 50 + 50))
    sub = sum(cents(i) for i in rows)
    total += sub
    print(f'#block(height: 7mm, width: 100%, breakable: false, sticky: true, spacing: 0pt)[#box(inset: 0mm)[group {g} total {money(sub)}]]')
    for i in rows:
        row = '#block(height: 6mm, width: 100%, breakable: false, spacing: 0pt)[' + place(0, 40, 'left', f'group {g}') + place(40, 30, 'right', money(cents(i))) + ']'
        if i == rows[-1]:
            row = '#block(breakable: false, spacing: 0pt)[' + row + '#block(height: 7mm, width: 100%, breakable: false, spacing: 0pt)[' + place(0, 40, 'left', 'Subtotal') + place(40, 30, 'right', money(sub)) + ']]'
        print(row)
print('#block(height: 8mm, width: 100%, breakable: false, spacing: 0pt)[' + place(0, 40, 'left', 'Grand total') + place(40, 30, 'right', money(total)) + ']')
