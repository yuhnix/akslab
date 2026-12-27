# Hints

## Hint 1

A model does not crash when it is wrong. Look at what it says instead: `kubectl -n
akslab-app logs deployment/forecast-check` shows the forecast and the reality per day. On
which days is the difference large? What is special about them?

## Hint 2

The predictor can use three models, and each has a card: `kubectl -n akslab-app get
configmap models -o yaml`. Do not only compare the errors. Compare with which days each
model was made, and on which days it was tested.

## Hint 3

One number was measured on days that look exactly like the days the model learned from. Such
an exam is too easy. Choose the model that knows this kind of weather, and remember that a
running Pod does not notice that a setting changed.
