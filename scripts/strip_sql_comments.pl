#!/usr/bin/env perl
# Strip SQL comments from stdin (or the file given as ARGV[0]) while
# respecting single-quoted string literals, so a '-- safe:' marker inside
# a string can never masquerade as a real annotation (or vice versa).
#
# Output preserves the SQL text (newlines kept for block comments).
# '-- safe:' line comments are replaced by the token @@KENYA_SAFE@@ on
# its own line so check-migrations.sh can honour the annotation.
use strict;
use warnings;

local $/;
my $data = <>;
$data = '' unless defined $data;

my $out = '';
my $state = 'code'; # code | string | block
my $len = length $data;

for (my $i = 0; $i < $len; $i++) {
    my $c = substr($data, $i, 1);
    my $two = substr($data, $i, 2);

    if ($state eq 'code') {
        if ($c eq "'") {
            $state = 'string';
            $out .= $c;
        } elsif ($two eq '/*') {
            $state = 'block';
            $out .= ' ';
            $i++;
        } elsif ($two eq '--') {
            my $j = index($data, "\n", $i);
            $j = $len if $j < 0;
            my $comment = substr($data, $i, $j - $i);
            if ($comment =~ /^--\s*safe:/i) {
                $out .= "\n" . '@@KENYA_SAFE@@' . "\n";
                $i = $j - 1; # loop increment lands on the newline
            } else {
                $i = $j - 1;
            }
        } else {
            $out .= $c;
        }
    } elsif ($state eq 'string') {
        $out .= $c;
        if ($c eq "'") {
            if (substr($data, $i + 1, 1) eq "'") {
                $out .= "'";
                $i++;
            } else {
                $state = 'code';
            }
        }
    } else { # block comment
        if ($two eq '*/') {
            $state = 'code';
            $i++;
        } elsif ($c eq "\n") {
            $out .= "\n";
        }
    }
}

print $out;
