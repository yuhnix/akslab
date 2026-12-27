# Hints

## Hint 1

Follow one question. `kubectl -n akslab-app logs deployment/exam` shows which document came
back, and with which score. A score of 1 means a perfect match, and 0 means that the two
have nothing in common. What do these scores tell about the search?

## Hint 2

Computers search by comparing lists of numbers. One service makes the list for the question,
and the other one made the lists for the documents. Read `search.py` in ConfigMap `rag`, and
see what decides which numbers a text gets.

## Hint 3

Both services tell in their first log line how they were started: `kubectl -n akslab-app
logs deployment/index` and `deployment/assistant`. Put the lines next to each other. Which
of the two did last week's improvement forget?
