# stupi-db 
the stupid replicated key-value database.

## About
stupi-db's name is inspired by the first line of git's manpage.

```bash
> man git
GIT(1)                                   Git Manual                                  GIT(1)

NAME
       git - the stupid content tracker
```
Note, though, that the similarities end there, it's design is not like git's. It certainly is not the fastest, most scalable solution, nor does it provide an "unusually rich" command set. It's a stupid key-value store -- you can put things in, you can take things out. You can use it however you want -- as a simple store, or create abstraction layers above it.

Under the hood it uses a B+ Tree that stores data as byte arrays and supports replication, using [Raft](https://raft.github.io/raft.pdf) for leader election.

# TLDR

Launch `./stupi-node`, interact with it via `./stupi-cli`, use `HELP` to list all commands. `PUT` keys and values, `GET` or `DEL` them. Iterate through values with `GETRANGE`, `TRAVERSE` and `CONTINUE`. Config via `CONF*` commands, config replication with `*NODE*` commands.

# How to use (Tutorial)

Clone this project and build it from the project directory:

```bash
go build -o stupi-node ./cmd/stupi-node
go build -o stupi-cli ./cmd/stupi-cli
```

First launch the node, you can set `-dir`, or `-listen` and `-advertise` for networking. We will cover a networked setup later. For now we'll run this on the same computer, using the default address `localhost:6969`:
```bash
./stupi-node
```
You will have to do a short setup for a new database. For this example, confirm creation with `y`, keep the default values and type `CREATE`. Use `-default` to skip setup when laucnhing node for the first time.

Then connect to that node via `stupi-cli` in another terminal:
```bash
./stupi-cli
```

Great job! Now see the list of commands with
```bash
localhost:6969>HELP
```

The list may be somewhat large and confusing.. if only there was a section where it lists the commands that stupi supports with explanations..

## The section where it lists the commands that stupi supports with explanations

We'll categorize the commands into three types -- configuration, database, network.

### Configuration

- `HELP` -- lists all commands
- `CONFLIST` -- list all config options for the current stage
- `CONFSET <setting> <value>` -- set a config option. For example `CONFSET PAGESIZE 8192` during setup.
- `CONFGET <setting>` -- get a config option. If you ran previous, `CONFGET PAGESIZE` would return 8192.  

### Database

- `PUT <key> <value>` -- put a value into the database, the main command.  Puts a key into a value, use quotes if you it is multiple words, e.g. `PUT TRUTH "man i love stupi-db"`. we upsert values, so `PUT TRUTH "boom"` would replace it.
- `GET <key>` -- get a key from the database. `GET TRUTH` should return the previously set value -- `"man i love stupi-db"` or `"boom"`
- `DEL <key>` -- delete a key from the database. Running `DEL X` and then `GET X` should return `"Not found"`

- `ALIAS <name> <target>` -- add an alias for value. usable with `$<name>`. E.g. `ALIAS hi TRUTH` `GET $hi` would return the content of TRUTH. (under the hood is stored as `__alias:hi`)
- `UNALIAS <name>` -- remove an alias
- `ALIASES` -- list aliases. (under the hood does a `GETRANGE __alias: __alias;`)

- `GETRANGE <start> <end>` -- get a range of values. Note that since data is stored as byte arrays, the range queries run like that, so some ordering may feel weird. Example
```bash
PUT x 1
PUT y 2
PUT z 3

localhost:6969> getrange x z
"x" = "1"
"y" = "2"
"z" = "3"
Count: 3
```
- `TRAVERSE <start> <page-size>` -- traverses through the values `page-size` at a time, starting at `start`, returns a cursor. For example:
```bash
localhost:6969> traverse x 2
"x" = "1"
"y" = "2"
Count: 2
HasMore: true
Cursor: "Cursor(2;1;y)"
```
- `CONTINUE <cursor>` -- continue with the cursor you got from TRAVERSE. 
```bash
Cursor: "Cursor(2;1;y)"
localhost:6969> CONTINUE "Cursor(2;1;y)"
"z" = "3"
Count: 1
HasMore: false
Cursor: "Cursor(2;1;z)"
```

### Network/Replicated

This is just a list of the commands. An example on how to use them is shown in the section below.

- `ADDNODE <ip>:<port>` -- add a node to the network. It will catch up to the current state once it's added.
- `NODES` -- list all known nodes.
- `REMOVENODE <key>` -- remove a node, use the key from `NODES`.
- `LEADER <key>` -- set a node as a leader by force.

## Using stupi-db in a replicated environment

> [!WARNING]
>  The communication isn't encrypted, there is no authentication and the security is pretty bad :D. We advise to not expose ports you run stupi on to the internet or to use it to store valuable data. Use stupi-db at your own discretion.

This section will cover practical usage of running this database with other nodes in a network. We will create three databases on the same computer, using different ports:

Get your listening and advertising IPs. We're using a local ip `192.168.1.67` here. On different computers, use each computer's ip for `-listen` instead (here it uses listen as default for advertise, but if you want you can provide it separately).

Start all three nodes :

```bash
./stupi-node -default -dir d1 -listen 192.168.1.67:6767 &

./stupi-node -default -dir d2 -listen 192.168.1.67:6969 &

./stupi-node -default -dir d3 -listen 192.168.1.67:6769 &
```

Then connect to the first node:

```bash
./stupi-cli -connect=192.168.1.157:6767
```

Add the other nodes to the same cluster (they will be caught up to the existing data and have to be empty when they're being added):

```bash
ADDNODE 192.168.1.157:6969
ADDNODE 192.168.1.157:6769
```

Now if we check NODES we should be able to see all of our nodes! yippee!

```bash
192.168.1.67:6767> NODES
219183 192.168.1.67:6767 leader (this node)
497472 192.168.1.67:6769 follower
739752 192.168.1.67:6969 follower
```

> If we lose the majority (two nodes die) -- we can't do any more writes.

We can override the leader to be any node we want with `LEADER` or delete nodes with `REMOVENODE`, those are pretty self-explanatory.

# Development

## Build docker

You can build and use the docker image, but it may require extra setup with docker settings.

```bash
docker build --target stupi-node -t stupi-node .
docker build --target stupi-cli -t stupi-cli .
```
