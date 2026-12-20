// Compare decimal strings without rounding through JavaScript's Number.
// The marketplace accepts version prefixes for display. A declared plugin
// requirement must be fully comparable before the panel can accept it.
function compareVersions(left: string, right: string, strict: boolean) {
  const pattern = strict
    ? /^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?$/
    : /^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?/i;
  const a = pattern.exec(left.trim());
  const b = pattern.exec(right.trim());
  if (!a || !b) return null;

  let result = 0;
  for (let i = 1; i <= 3; i++) {
    const x = (a[i] || "0").replace(/^0+(?=\d)/, "");
    const y = (b[i] || "0").replace(/^0+(?=\d)/, "");
    // Even later parts must parse, as in internal/plugin/version.go.
    if (strict && (overflowsInt64(x) || overflowsInt64(y))) return null;
    if (result === 0 && x !== y) {
      result = x.length === y.length ? (x > y ? 1 : -1) : Math.sign(x.length - y.length);
    }
  }
  return result;
}

function overflowsInt64(value: string) {
  return value.length > 19 || (value.length === 19 && value > "9223372036854775807");
}

export function isVersionNewer(candidate: string, installed: string) {
  const order = compareVersions(candidate, installed, false);
  return order === null ? candidate !== installed : order > 0;
}

export function isKomariCompatible(constraint: string | undefined, current: string) {
  const requirement = constraint?.trim();
  if (!requirement) return true;
  const operator = requirement.match(/^(>=|<=|>|<|=)/)?.[0] ?? "";
  const order = compareVersions(current, requirement.slice(operator.length), true);
  if (order === null) return false;
  switch (operator) {
    case ">=": return order >= 0;
    case ">": return order > 0;
    case "<=": return order <= 0;
    case "<": return order < 0;
    default: return order === 0;
  }
}
