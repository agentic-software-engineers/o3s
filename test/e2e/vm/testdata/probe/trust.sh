#!/bin/sh
#
# NAME
#        trust.sh — name what a container inside the cage trusts
#
# SYNOPSIS
#        trust.sh <issuer> <url>
#
# DESCRIPTION
#        Prints the container's trust variables, how many CAs in its system bundle carry the
#        issuer's name, and the handshake a client holding that bundle makes with the url.
#
# SEE ALSO
#        Dockerfile, ../../vm_test.go

issuer="$1"
url="$2"
bundle=/etc/ssl/certs/ca-certificates.crt

echo "trust variables:"
env | grep -i -E 'ssl|cert|ca_bundle|cainfo' | sort

echo "CAs in ${bundle} named ${issuer}:"
openssl crl2pkcs7 -nocrl -certfile "${bundle}" | openssl pkcs7 -print_certs -noout | grep -c "${issuer}"

echo "handshake with ${url} trusting ${bundle}:"
curl -sS -v -o /dev/null --cacert "${bundle}" "${url}" 2>&1 | grep -i -E 'CAfile|issuer|verify|SSL connection|error'
