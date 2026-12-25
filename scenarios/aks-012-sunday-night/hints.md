# Hints

## Hint 1

There are three separate questions: *what* is updated automatically, *when* that may
start, and *what the application tolerates* while a node is emptied. AKS answers the
first two, Kubernetes the third.

## Hint 2

AKS has one channel for Kubernetes versions and another for the operating system of the
nodes. Planned maintenance has a schedule with a fixed name for each of them, and a
third one, `default`, for something else. Read about the names before you create them.
Think about the order as well: what may happen between switching on updates and setting
the window?

## Hint 3

`az aks maintenanceconfiguration add` takes a weekly schedule, a start time, a UTC offset
and a duration. The channels are options of `az aks update`. For the site, look for the
Kubernetes object that limits voluntary evictions. With two replicas, which number
keeps one running and still lets the other move?
