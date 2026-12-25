// An Oxlint rule for make tests-check. It rejects assertions in the browser
// tests that pass or fail whatever the application does, such as
// expect(name).toBe(name).
//
// Like check-tests.go, it reports only what the source alone proves. It
// ignores comparisons of two calls, which can test uniqueness or determinism.
// Whether an expected value is independent of the application is left to
// review.

const comparisonOperators = new Set(["==", "!=", "===", "!==", "<", "<=", ">", ">="]);

// The matchers that compare the received value with their first argument.
const comparisonMatchers = new Set([
  "toBe",
  "toBeCloseTo",
  "toBeGreaterThan",
  "toBeGreaterThanOrEqual",
  "toBeLessThan",
  "toBeLessThanOrEqual",
  "toContain",
  "toContainEqual",
  "toEqual",
  "toMatch",
  "toMatchObject",
  "toStrictEqual",
]);

const matcherModifiers = new Set(["not", "resolves", "rejects"]);

const constantNames = new Set(["undefined", "NaN", "Infinity"]);

const noTautology = {
  create(context) {
    const { sourceCode } = context;

    // Compares tokens, so that spaces, comments and parentheses do not count.
    function sameValue(a, b) {
      return isRepeatable(a) && isRepeatable(b) && tokens(a) === tokens(b);
    }

    function tokens(node) {
      return sourceCode
        .getTokens(node)
        .map((token) => token.value)
        .join(" ");
    }

    return {
      BinaryExpression(node) {
        if (comparisonOperators.has(node.operator) && sameValue(node.left, node.right)) {
          const name = sourceCode.getText(node.left);
          context.report({
            node,
            message: `${name} is compared with itself (use Number.isNaN to detect NaN)`,
          });
        }
      },
      CallExpression(node) {
        const assertion = parseAssertion(node);
        if (!assertion) return;
        const { received, matcher, expected } = assertion;
        if (isLiteral(received) && expected.every(isLiteral)) {
          context.report({ node, message: `${matcher} checks nothing but literals` });
        } else if (
          comparisonMatchers.has(matcher) &&
          expected.length > 0 &&
          sameValue(received, expected[0])
        ) {
          const name = sourceCode.getText(received);
          context.report({ node, message: `${matcher} compares ${name} with itself` });
        }
      },
    };
  },
};

// Returns the parts of expect(received).matcher(...expected), with modifiers
// such as .not and with expect.soft, or undefined for any other call.
function parseAssertion(call) {
  const { callee } = call;
  if (callee.type !== "MemberExpression" || callee.computed) return undefined;
  let subject = callee.object;
  while (subject.type === "MemberExpression" && matcherModifiers.has(subject.property.name)) {
    subject = subject.object;
  }
  if (subject.type !== "CallExpression" || !isExpect(subject.callee)) return undefined;
  const [received] = subject.arguments;
  return received && { received, matcher: callee.property.name, expected: call.arguments };
}

function isExpect(callee) {
  if (callee.type === "MemberExpression") {
    return isExpect(callee.object) && callee.property.name === "soft";
  }
  return callee.type === "Identifier" && callee.name === "expect";
}

// Reports whether evaluating the expression twice gives the same value.
function isRepeatable(node) {
  switch (node.type) {
    case "Identifier":
    case "ThisExpression":
      return true;
    case "MemberExpression":
      return isRepeatable(node.object) && (!node.computed || isRepeatable(node.property));
    case "BinaryExpression":
    case "LogicalExpression":
      return isRepeatable(node.left) && isRepeatable(node.right);
    default:
      return isComposedOf(isRepeatable, node);
  }
}

// Reports whether the expression names no value of the application or the test.
function isLiteral(node) {
  if (node.type === "Identifier") return constantNames.has(node.name);
  return isComposedOf(isLiteral, node);
}

// Reports whether the expression is a literal, or an array, object, template,
// unary operation or type annotation whose every part passes the check.
function isComposedOf(check, node) {
  switch (node.type) {
    case "Literal":
      return true;
    case "TemplateLiteral":
      return node.expressions.every(check);
    case "ArrayExpression":
      return node.elements.every((element) => element !== null && check(element));
    case "ObjectExpression":
      return node.properties.every(
        (property) =>
          property.type === "Property" &&
          (!property.computed || check(property.key)) &&
          check(property.value),
      );
    case "UnaryExpression":
      return node.operator !== "delete" && check(node.argument);
    case "ChainExpression":
    case "TSAsExpression":
    case "TSNonNullExpression":
    case "TSSatisfiesExpression":
      return check(node.expression);
    default:
      return false;
  }
}

export default {
  meta: { name: "web-tests" },
  rules: { "no-tautology": noTautology },
};
