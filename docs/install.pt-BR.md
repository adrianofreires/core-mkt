# Como instalar o Core MKT em um servidor

*[In English](./install.md)*

Este guia leva um servidor Linux limpo até uma instalação funcionando, com HTTPS e backup. Leva cerca de 30 minutos.

## 1. Antes de começar

- **Um servidor** com Ubuntu 24.04 ou Debian 13, 2 processadores, 4 GB de memória e 40 GB de disco. Com 2 GB de memória, crie 2 GB de swap, porque construir a imagem usa até 1,6 GB. As portas 80 e 443 precisam estar abertas e livres: nenhum outro servidor web na máquina. Se ela já tem Traefik em Docker Swarm, veja [o servidor já tem Traefik](#quando-o-servidor-já-tem-traefik).
- **Um domínio** para a agência, como `erp.exemplo.com.br`. No DNS, crie um registro `A` com o endereço IPv4 do servidor. Só crie um registro `AAAA` se o servidor tiver IPv6: um registro errado impede o certificado.
- **Uma conta de SMTP** de qualquer provedor, como a Brevo, com o endereço ou o domínio do remetente confirmado lá. Você pode fazer essa parte depois, mas até lá ninguém recebe convites nem recupera a senha.
- **Um gerenciador de senhas**, ou outro lugar seguro fora do servidor, para guardar uma chave.

Confira o DNS no seu computador. A resposta precisa ser o endereço do servidor:

```bash
nslookup erp.exemplo.com.br
```

## 2. Instalar

Entre no servidor por SSH como `root` e instale o Git e o Docker ([outras formas de instalar o Docker](https://docs.docker.com/engine/install/)):

```bash
apt update && apt install -y git curl
curl -fsSL https://get.docker.com | sh
```

Depois baixe o Core MKT e instale:

```bash
git clone https://github.com/adrianofreires/core-mkt.git /opt/core-mkt
cd /opt/core-mkt/deploy
./core-mkt install
```

O comando cria as próprias senhas, guarda em `deploy/.env`, constrói a imagem e liga o sistema. No fim aparecem `Core MKT is running.` e os próximos passos.

## 3. Guardar a chave mestra em outro lugar

```bash
grep VAULT_KEYS .env
```

Copie essa linha agora para o gerenciador de senhas. Ela cifra os segundos fatores e as senhas do cofre de acessos no banco. **Depois de restaurar um backup sem ela, ninguém que tenha segundo fator consegue entrar, e todas as senhas do cofre se perdem.** Guarde longe dos backups também: quem tiver os dois consegue abrir esses segredos.

## 4. Criar a agência

```bash
./core-mkt run agency:create --name "Minha agência" --domain erp.exemplo.com.br --owner-name "Ana" --owner-email ana@exemplo.com.br --locale pt-BR --timezone America/Sao_Paulo --currency BRL --country BR
./core-mkt run user:password --domain erp.exemplo.com.br --email ana@exemplo.com.br
```

O segundo comando mostra a senha do dono. Abra `https://erp.exemplo.com.br`, entre e configure o segundo fator. A primeira visita demora alguns segundos, porque o certificado é emitido nesse momento.

## 5. Ligar o envio de e-mail

Abra o arquivo com `nano .env` e preencha com os dados do seu provedor:

```bash
MAIL_MAILER=smtp
MAIL_HOST='smtp-relay.brevo.com'
MAIL_PORT=587
MAIL_USERNAME='o usuário do provedor'
MAIL_PASSWORD='a chave do provedor'
MAIL_ENCRYPTION=starttls
MAIL_FROM_ADDRESS='nao-responda@exemplo.com.br'
MAIL_FROM_NAME='Minha agência'
```

Aplique a mudança e envie um teste:

```bash
./core-mkt start
./core-mkt run mail:test --to voce@exemplo.com.br
```

Se o teste não conseguir conectar, a empresa do servidor pode bloquear a porta 587. Peça a liberação ou tente a porta 2525, que a Brevo e outros provedores também aceitam.

**Alguns provedores reescrevem os links para contar cliques**, e a Brevo faz isso em todos os e-mails. Os links de convite e de senha passam então pelo provedor e ficam nos registros dele. Cada um funciona uma vez só e por tempo limitado, mas quem entrar na conta do provedor pode vê-lo antes disso. Proteja essa conta com segundo fator e dê acesso a poucas pessoas. A Brevo só desliga o rastreamento em contas Enterprise. Em outro provedor, desligue no painel dele.

## 6. Ligar o backup diário

Isto faz um backup todo dia às 3h, no fuso horário do servidor, e guarda os últimos 14:

```bash
echo '0 3 * * * root /opt/core-mkt/deploy/core-mkt backup >>/var/log/core-mkt-backup.log 2>&1' > /etc/cron.d/core-mkt
```

Faça o primeiro agora com `./core-mkt backup`. Os arquivos ficam em `/opt/core-mkt/deploy/backups`.

### Enviar os backups para outro lugar

**Um backup que fica só no servidor se perde junto com ele.** O sistema pode cifrar cada um e enviar para qualquer armazenamento que fale S3. Este exemplo usa o Backblaze B2, em que [os primeiros 10 GB não custam nada](https://www.backblaze.com/cloud-storage/pricing). Escolha uma empresa diferente da do servidor e da que guarda os arquivos.

1. Crie o par de chaves:

```bash
./core-mkt run backup:key
```

   **Guarde a chave privada no gerenciador de senhas, e nunca no servidor.** Sem ela ninguém abre os backups, nem você. O servidor só tem a pública, então quem o invadir não consegue ler os backups que já saíram.

2. No Backblaze, crie um bucket só para os backups: privado, com o **Object Lock** ligado. Depois, nas configurações dele, escolha 14 dias de retenção, e o modo Governance se ele perguntar: [sem um prazo ele não protege nada](https://www.backblaze.com/docs/cloud-storage-enable-and-manage-lock-features). Nesses dias, apagar um backup exige uma permissão especial. O modo Compliance é mais forte, mas ninguém consegue mudá-lo depois.
3. Nas regras de ciclo de vida (Lifecycle Settings) do bucket, esconda os arquivos depois de 30 dias e apague 1 dia depois disso. O sistema nunca apaga um backup de lá: sem essa regra, eles ficam, e custam, para sempre.
4. Crie uma chave de aplicação (Application Key) com leitura e escrita, só para esse bucket. [A chave mestra não funciona com S3](https://www.backblaze.com/apidocs/introduction-to-the-s3-compatible-api).
5. Preencha as variáveis em `deploy/.env` e rode `./core-mkt start`:

```bash
BACKUP_PUBLIC_KEY='age1...'
BACKUP_ENDPOINT='https://s3.us-west-004.backblazeb2.com'
BACKUP_BUCKET='o nome do bucket'
BACKUP_REGION=us-west-004
BACKUP_ACCESS_KEY='o keyID'
BACKUP_SECRET_KEY='o applicationKey'
BACKUP_ALERT_TO='voce@exemplo.com.br'
BACKUP_ALERT_LOCALE=pt-BR
```

   A região é a que aparece no endereço que o Backblaze mostra para o bucket.

6. Teste, e envie o primeiro:

```bash
./core-mkt run backup:check
./core-mkt backup
./core-mkt run backup:list
```

`BACKUP_ALERT_TO` recebe um e-mail quando um backup falha ou não sai do servidor, no máximo uma vez por dia. **Se o servidor inteiro parar, ninguém envia esse e-mail**, então olhe a lista de vez em quando. Os arquivos dos clientes não estão nesses backups: eles têm [a própria cópia](#7-arquivos).

**Depois, [guarde as chaves em dois lugares e teste se um backup volta](./backups.pt-BR.md).** Sem isso, você só supõe que tem um.

**Nunca use as configurações de um servidor em outra instalação**, como uma de teste: os backups dos dois se misturariam.

### Copiar os backups à mão

Por exemplo, a partir do seu computador:

```bash
scp -r root@erp.exemplo.com.br:/opt/core-mkt/deploy/backups ./backups-core-mkt
```

Esses arquivos têm os dados dos seus clientes e não são cifrados, então escolha um lugar que os cifre. Teste uma restauração em outro servidor antes de precisar dela.

## 7. Arquivos

Os arquivos de clientes, projetos e tarefas ficam fora do servidor, em um armazenamento que fala S3. Qualquer um serve. Este exemplo usa o Cloudflare R2, em que [os primeiros 10 GB não custam nada](https://developers.cloudflare.com/r2/pricing/). Sem um armazenamento, as pessoas só conseguem acrescentar links.

1. No R2, crie um bucket só para o Core MKT. Nunca o deixe público.
2. Crie um token de API com a permissão **Object Read & Write**, só para esse bucket. Guarde as duas chaves dele no gerenciador de senhas.
3. Nas configurações do bucket, acrescente esta política de CORS, com o endereço de cada agência. Sem ela, o navegador não consegue enviar arquivos:

```json
[
  {
    "AllowedOrigins": ["https://erp.exemplo.com.br"],
    "AllowedMethods": ["PUT"],
    "AllowedHeaders": ["Content-Type"],
    "MaxAgeSeconds": 3600
  }
]
```

4. Preencha as variáveis em `deploy/.env` e rode `./core-mkt start`:

```bash
STORAGE_ENDPOINT='https://<conta>.r2.cloudflarestorage.com'
STORAGE_BUCKET='core-mkt'
STORAGE_REGION=auto
STORAGE_ACCESS_KEY='a chave de acesso'
STORAGE_SECRET_KEY='a chave secreta'
```

5. Teste. O comando diz o que está errado:

```bash
./core-mkt run storage:check --origin https://erp.exemplo.com.br
```

**O backup do banco não tem os arquivos.** Para ter uma cópia deles, crie outro bucket, de preferência em outra empresa, e preencha as mesmas cinco variáveis com `STORAGE_COPY_` no lugar de `STORAGE_`. Cada arquivo novo vai também para lá, em até uma hora. Se o armazenamento principal perder arquivos, `./core-mkt run files:check --restore` traz de volta.

**Nunca use o bucket de um servidor em outra instalação**, como uma de teste: ela apagaria os arquivos que alguém excluiu ali, mesmo que a primeira ainda precise deles. Quem exclui um arquivo pode trazê-lo de volta por 30 dias, e só depois ele sai dos dois buckets. Por isso, um backup com mais de 30 dias pode citar arquivos que não existem mais.

Cada agência tem 10 GB, até você mudar `STORAGE_QUOTA_GB`. `0` tira o limite.

### O antivírus

Sem ele, só entram imagens (PNG, JPG, WebP e GIF), e o sistema abre cada uma para conferir. Com o ClamAV entram também documentos, vídeos e os outros tipos. Ele ocupa 1 GB de memória, e até 3 GB por um momento, cada vez que a lista de vírus muda. **Não ligue com menos de 4 GB livres**: sem memória, o servidor pode derrubar o banco.

Para ligar, preencha estas duas linhas em `deploy/.env` e rode `./core-mkt start`:

```bash
COMPOSE_PROFILES=antivirus
CLAMAV_ADDRESS=clamav:3310
```

Ele leva alguns minutos para ficar pronto, e até lá os arquivos esperam. A lista de vírus muda sozinha, quase sempre todo dia. O `storage:check` falha quando ela tem mais de 7 dias, e as linhas do `freshclam` no log do serviço `clamav` dizem o motivo. Nenhum antivírus acha tudo: ele não substitui o cuidado com arquivos de estranhos.

## Quando o servidor já tem Traefik

Se você administra o servidor pelo Portainer, use o [guia do Portainer](./install-portainer.pt-BR.md). Esta parte é para quem prefere o terminal, quando o Traefik v3 em Docker Swarm já ocupa as portas 80 e 443. O servidor precisa ser um manager do swarm. Siga o mesmo guia, com outro comando no passo 2:

```bash
git clone https://github.com/adrianofreires/core-mkt.git /opt/core-mkt
cd /opt/core-mkt/deploy
./core-mkt install --traefik-network network_swarm_public --domain erp.exemplo.com.br
```

- `--traefik-network` é a rede entre o Traefik e os seus outros sistemas. `docker network ls --filter driver=overlay` lista as redes.
- Acrescente `--traefik-resolver` se o emissor de certificados do seu Traefik não se chama `letsencryptresolver`, e `--traefik-entrypoint` se a entrada HTTPS dele não é `websecure`. Os dois nomes estão nas labels dos seus outros sistemas.

O que muda em relação ao resto do guia:

- **Quem emite o certificado é o Traefik**, e ele precisa conhecer cada domínio. Antes de criar outra agência, acrescente o domínio dela em `DOMAINS`, no `deploy/.env`, depois de uma vírgula, e rode `./core-mkt start`. O Traefik leva até 30 segundos para perceber.
- **No Portainer** aparecem a stack `core-mkt-edge`, que é só a porta para o Traefik, e os contêineres `core-mkt-server`. Mude-os apenas pelo `./core-mkt`.
- **O endereço de quem assina um contrato** só chega quando o Traefik publica as portas em modo `host`. Veja [o endereço real de quem assina](./install-portainer.pt-BR.md#o-endereço-real-de-quem-assina).
- **O Core MKT tem o próprio banco.** Ele não usa o PostgreSQL que o servidor já tem, e os seus outros sistemas não alcançam o banco dele.
- Construir a imagem tira processador e memória dos seus outros sistemas por alguns minutos. Instale e atualize fora do horário de pico, com pelo menos 2 GB de memória livre.
- Quando uma página não abrir, veja `docker service logs core-mkt-edge_proxy` e o registro do seu Traefik, em vez de `./core-mkt logs caddy`.

Para restaurar em um servidor novo, use o comando desta parte se ele também tiver Traefik, ou o do passo 2 se estiver limpo. O mesmo backup serve nos dois.

## Restaurar um backup

No mesmo servidor, diga qual arquivo:

```bash
cd /opt/core-mkt/deploy
./core-mkt restore backups/core-mkt-20260131T030000Z.dump
```

Em um servidor novo:

1. Siga o passo 2 deste guia.
2. Em `deploy/.env`, troque a linha `VAULT_KEYS` pela que você guardou e preencha de novo os dados do e-mail e do armazenamento.
3. Copie o backup para o servidor e rode `./core-mkt restore <arquivo>`. Se ele está no armazenamento dos backups, preencha as linhas `BACKUP_*` e traga-o com `./core-mkt run backup:list` e `./core-mkt fetch <nome>`, que pede a chave privada.
4. Aponte o DNS do domínio para o servidor novo.

O comando pede para você digitar `restore`. Antes de trocar qualquer coisa ele confere o arquivo e a chave mestra, e não muda nada se algo estiver errado. Ele guarda o que havia antes, e todos precisam entrar de novo. Use a mesma versão do Core MKT que fez o backup, ou uma mais nova.

### Quando a chave mestra se perdeu

As senhas do cofre de acessos se perdem: escreva cada uma de novo. O resto do backup funciona.

Restaure com `./core-mkt restore <arquivo> --lost-key`. Depois rode este comando para cada pessoa que tem segundo fator, e ela configura outro na próxima vez que entrar:

```bash
./core-mkt run user:reset-two-factor --domain erp.exemplo.com.br --email ana@exemplo.com.br
```

## Trocar a chave mestra

Troque quando alguém que não devia pode ter visto a chave, ou quando quem cuidava do servidor sair. Os segredos continuam no banco e passam para a chave nova.

1. Faça um backup e uma chave nova:

   ```bash
   ./core-mkt backup
   ./core-mkt run vault:key
   ```

2. Em `deploy/.env`, coloque a chave nova primeiro em `VAULT_KEYS` e mantenha a antiga depois de uma vírgula, assim: `VAULT_KEYS='<nova>,<antiga>'`. Rode `./core-mkt start`. Guarde o valor novo agora no gerenciador de senhas, junto do antigo.
3. Passe os segredos para a chave nova:

   ```bash
   ./core-mkt run vault:rotate
   ```

   O comando pode parar a qualquer momento, e nada se perde: rode de novo e ele continua de onde parou.
4. Confira que o banco só precisa da chave nova:

   ```bash
   ./core-mkt keys
   ```

5. Só então tire a chave antiga de `VAULT_KEYS` e rode `./core-mkt start`.

Guarde a chave antiga no gerenciador de senhas enquanto guardar backups de antes da troca: restaurar um deles exige que ela esteja em `VAULT_KEYS`, depois da nova. **Chave nova não protege o que já vazou.** Quem tem a chave antiga e um backup antigo ainda abre as senhas daquele backup, então troque também essas senhas nos clientes.

## O cofre de acessos

Cada cliente pode ter uma aba com as senhas que a agência guarda dele, cifradas com a chave mestra. **Ele vem desligado, e ligar é uma decisão de quem responde pelo servidor.**

Em dezembro de 2026 o código do cofre passou por uma revisão de segurança feita por inteligência artificial, o mesmo tipo de ferramenta que o escreveu. A revisão não achou falha crítica nem alta, e o que achou de gravidade média foi corrigido ou reduzido na mesma versão. **Nenhuma empresa especializada o revisou**, e uma revisão como essa pode deixar passar o que uma pessoa experiente acharia. Ligar o cofre é aceitar esse risco.

Antes de ligar:

- Guarde a chave mestra longe do servidor e dos backups, e copie os backups para um lugar que os cifre. Quem tem um backup e a chave abre todas as senhas.
- Ligue o e-mail. Os donos recebem um aviso quando alguém abre senhas 40 vezes em uma hora, e cada pessoa recebe um quando a verificação em duas etapas dela é ativada ou removida.

Uma função que abre senhas só vai para quem já tem verificação em duas etapas. Cada pessoa abre senhas no máximo 200 vezes em 24 horas.

Para ligar, acrescente a linha `CLIENT_VAULT=true` em `deploy/.env` e rode `./core-mkt start`. Quem controla o servidor e a chave mestra consegue abrir todas as senhas, e perder a chave mestra é perder todas elas.

## O portal do cliente

O portal é onde os contatos dos clientes entram, com a senha deles, para ver o que a agência mostra. **Ele vem fechado**, e fechado todo endereço dele responde "página não encontrada", e um link de aprovação também. Só o abra para clientes de verdade depois que uma empresa de fora revisar a segurança do sistema e não restar falha crítica ou alta.

Para experimentar antes, use o modo de teste: só entram os e-mails que você listar. Acrescente em `deploy/.env` e rode `./core-mkt start`:

```bash
CLIENT_PORTAL=test
CLIENT_PORTAL_TESTERS=teste@exemplo.com.br,outro@exemplo.com.br
```

O e-mail de teste precisa ser diferente do da equipe, porque a mesma pessoa não pode ser da equipe e contato de um cliente. Um apelido do seu e-mail, como `ana+portal@exemplo.com.br`, serve. Depois escolha em Configurações, Portal do cliente, o que os clientes podem ver, e convide o contato na página do cliente. O convite sai por e-mail, então a instalação precisa enviar e-mails. Quem você tirar da lista sai do portal na hora. `CLIENT_PORTAL=on` abre para todos os convidados, e `off` fecha.

O portal fica no endereço da agência, em `/portal`. Para dar a ele um endereço próprio, onde nada da equipe existe, aponte o DNS para o servidor e rode:

```bash
./core-mkt run agency:portal-domain --domain erp.exemplo.com.br --portal clientes.exemplo.com.br
```

O certificado sai sozinho. Atrás do Traefik, acrescente também o endereço novo em `DOMAINS`, no `deploy/.env`, separado por vírgula, e rode `./core-mkt start`.

Os contatos recebem e-mails sobre o que espera por eles. As respostas vão para o e-mail de contato de **Configurações › Portal do cliente**, então preencha-o: sem ele, a resposta vai para o remetente da instalação, que talvez ninguém leia.

Com o cofre também ligado, os clientes podem enviar, trocar e apagar pelo portal as senhas das contas deles, e ninguém lê uma senha de volta por lá. Ligue **Acessos** em **Configurações › Portal do cliente**. O contato precisa da verificação em duas etapas para enviar. A revisão de segurança do cofre não cobriu esta parte, então vale a mesma regra: só para testes até uma empresa de fora revisar.

## Atualizar

```bash
cd /opt/core-mkt/deploy
git pull
./core-mkt update
```

O comando faz um backup antes de tudo. O sistema fica fora do ar por alguns segundos enquanto troca de versão. Atualize também o próprio servidor: `apt update && apt upgrade`.

## Quando algo dá errado

| O que você vê | O que fazer |
|---|---|
| O navegador diz que a conexão não é segura ou falhou | Confira se o DNS aponta para o servidor, se as portas 80 e 443 estão abertas também na empresa do servidor e se a agência foi criada exatamente com esse domínio. O motivo aparece em `./core-mkt logs caddy` |
| `address already in use` na instalação | Outro programa usa a porta 80 ou 443, como Apache ou nginx. Pare esse programa e rode `./core-mkt start`. Se for o Traefik em Docker Swarm, não pare: veja [o servidor já tem Traefik](#quando-o-servidor-já-tem-traefik) |
| Erro 502 | A aplicação está ligando ou parou. Veja `./core-mkt logs app` |
| Os e-mails não chegam | Rode `mail:test` de novo e veja `./core-mkt logs worker` e o registro do próprio provedor |
| O `deploy/.env` foi apagado, mas o banco continua lá | Não pare os contêineres: `docker inspect core-mkt-server-app-1 core-mkt-server-postgres-1` ainda mostra os valores. Escreva o arquivo de novo com eles, no formato de outra instalação |
| O disco encheu | Imagens antigas ocupam espaço depois das atualizações: `docker image prune` remove as que ficaram sem nome. Veja também o tamanho de `deploy/backups` |
