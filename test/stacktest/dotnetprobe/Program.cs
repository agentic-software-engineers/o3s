// The probe asks a URL through the proxy the environment names with the certificate checks .NET's HttpClient runs by
// default, the chain to the system's trust store, the name and the validity with no revocation check, and prints the
// status the host answered and the issuer of the certificate it was shown.
using System.Net.Security;

// Turn away a call without the one URL it asks
if (args.Length != 1)
{
    Console.Error.WriteLine("usage: o3s-dotnet-probe URL");
    return 2;
}
string? issuer = null;
var handler = new SocketsHttpHandler
{
    SslOptions = new SslClientAuthenticationOptions
    {
        // Note the issuer, and take .NET's own verdict on the chain as it stands
        RemoteCertificateValidationCallback = (_, certificate, _, errors) =>
        {
            issuer = certificate?.Issuer;
            return errors == SslPolicyErrors.None;
        },
    },
};
using var client = new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(20) };
try
{
    using var response = await client.GetAsync(args[0]);
    Console.WriteLine($"{(int)response.StatusCode} {issuer}");
    return 0;
}
// Name a request whose certificate .NET turns away, or that fails another way
catch (HttpRequestException e)
{
    Console.Error.WriteLine(e);
    return 1;
}
